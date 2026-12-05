package service

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

func validateHomepageSetting(home *model.HomepageSetting) error {
	if home == nil {
		return nil
	}
	if len(home.Banners) > 20 {
		return fmt.Errorf("首页轮播图最多 20 项")
	}
	if home.Banners == nil {
		home.Banners = []model.HomepageBanner{}
	}

	for i := range home.Banners {
		banner := &home.Banners[i]
		for _, item := range []struct {
			value    *string
			label    string
			required bool
		}{
			{&banner.ImageURL, "图片地址", true}, {&banner.VideoURL, "视频地址", false}, {&banner.LinkURL, "跳转链接", false},
		} {
			if err := validateContentURL(item.value, fmt.Sprintf("首页轮播 %d 的%s：", i+1, item.label), item.required); err != nil {
				return err
			}
		}
	}
	return validateContentURL(&home.ButtonURL, "首页介绍区按钮链接：", false)
}

func validateContentURL(value *string, label string, required bool) error {
	*value = strings.TrimSpace(*value)
	if *value == "" && !required {
		return nil
	}
	parsed, err := url.Parse(*value)
	if err == nil && parsed.User == nil && !strings.ContainsAny(*value, "\\\r\n\t") {
		if (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" {
			return nil
		}
		if strings.HasPrefix(*value, "/") && !strings.HasPrefix(*value, "//") && parsed.Host == "" && parsed.Scheme == "" {
			return nil
		}
	}
	return fmt.Errorf("%s请填写 HTTP(S) 地址或以 / 开头的站内路径", label)
}
