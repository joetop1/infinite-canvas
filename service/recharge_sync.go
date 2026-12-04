package service

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/tigerowo/infinite-canvas/repository"
)

var rechargeSyncOnce sync.Once

// Sequential runs prevent overlap. Notifications and confirmation use the same atomic receipt.
func StartRechargeSyncScheduler() {
	rechargeSyncOnce.Do(func() {
		go func() {
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				if err := syncCasdoorRecharges(ctx); err != nil {
					log.Printf("Casdoor recharge sync: %v", err)
				}
				cancel()
				time.Sleep(30 * time.Second)
			}
		}()
	})
}

func syncCasdoorRecharges(ctx context.Context) error {
	settings, err := repository.GetSettings()
	if err != nil || !settings.Private.Recharge.Enabled {
		return err
	}
	s := settings.Private.Recharge
	if !rechargeName.MatchString(s.Organization) || s.APIKey == "" || s.APISecret == "" {
		return rechargeError("自动充值查询凭据未配置")
	}
	products := map[string]bool{}
	for _, pack := range s.Packages {
		products[pack.Product] = true
	}
	// Page the organization's own payments; keep disabled historical SKU mappings eligible.
	for page := 1; page <= 20; page++ {
		var payments []rechargePayment
		query := url.Values{"owner": {s.Organization}, "p": {strconv.Itoa(page)}, "pageSize": {"50"}, "sortField": {"created_time"}, "sortOrder": {"descend"}}
		if err := casdoorRequest(ctx, settings, http.MethodGet, "get-payments", query, &payments); err != nil {
			return err
		}
		for _, p := range payments {
			if err := ctx.Err(); err != nil {
				return err
			}
			if p.Owner != s.Organization || !rechargeName.MatchString(p.Name) || p.Type != "Stripe" ||
				(p.State != "Created" && p.State != "Paid") || len(p.Products) != 1 || !products[p.Products[0]] {
				continue
			}
			if _, err := SettleCasdoorPayment(ctx, p.Owner+"/"+p.Name, ""); err != nil {
				log.Printf("Casdoor recharge pending %s/%s: %v", p.Owner, p.Name, err)
			}
		}
		if len(payments) < 50 {
			return nil
		}
	}
	return fmt.Errorf("自动充值本轮已达 1000 条上限，请检查组织付款量")
}
