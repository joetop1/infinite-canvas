package handler

import (
	"encoding/json"
	"io"
	"log"
	"net/http"

	"github.com/tigerowo/infinite-canvas/service"
)

func RechargeInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _ := service.UserFromContext(r.Context())
	data, err := service.UserRechargeInfo(user)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, data)
}
func ConfirmRecharge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _ := service.UserFromContext(r.Context())
	var input struct {
		PaymentID string `json:"paymentId"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		Fail(w, "交易编号格式错误")
		return
	}
	data, err := service.SettleCasdoorPayment(r.Context(), input.PaymentID, user.ID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, data)
}
func CasdoorPaymentWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		FailWithStatus(w, 400, "支付通知过大或无效")
		return
	}
	if err := service.CasdoorRechargeWebhook(r.Context(), r.Header.Get("X-Canvas-Payment-Secret"), body); err != nil {
		log.Printf("Casdoor payment notification failed: %v", err)
		FailWithStatus(w, 503, "支付通知未完成，请稍后重试或由管理员核对")
		return
	}
	OK(w, true)
}
