package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tigerowo/infinite-canvas/model"
)

func validateAnnouncementSetting(setting *model.AnnouncementSetting) error {
	if setting == nil {
		return nil
	}
	if len(setting.Items) > 20 {
		return fmt.Errorf("顶部公告最多 20 条")
	}
	if setting.Items == nil {
		setting.Items = []model.Announcement{}
	}
	for i := range setting.Items {
		item := &setting.Items[i]
		item.Text, item.LinkText = strings.TrimSpace(item.Text), strings.TrimSpace(item.LinkText)
		if item.Text == "" || utf8.RuneCountInString(item.Text) > 1000 {
			return fmt.Errorf("第 %d 条公告文案需为 1–1000 个字符", i+1)
		}
		if utf8.RuneCountInString(item.LinkText) > 80 {
			return fmt.Errorf("第 %d 条公告的链接文字最多 80 个字符", i+1)
		}
		if err := validateContentURL(&item.LinkURL, fmt.Sprintf("第 %d 条公告跳转链接：", i+1), false); err != nil {
			return err
		}
	}
	// Derive the dismissal version from the saved content, never trust a client revision.
	setting.Revision = ""
	content, _ := json.Marshal(setting)
	hash := sha256.Sum256(content)
	setting.Revision = hex.EncodeToString(hash[:])
	return nil
}
