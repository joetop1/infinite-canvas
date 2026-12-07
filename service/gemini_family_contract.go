package service

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Only these reviewed endpoints may bypass the generic unknown-video-policy gate.
func GeminiFamilyContractMode(name string) string {
	name = strings.SplitN(name, "?", 2)[0]
	const prefix = "google/gemini-omni-flash/v1.2/"
	if !strings.HasPrefix(name, prefix) {
		return ""
	}
	mode := strings.TrimPrefix(name, prefix)
	switch mode {
	case "edit", "extend", "reference-to-video", "upscale":
		return mode
	}
	return ""
}

func ValidateGeminiFamilyCanonicalInput(name string, body map[string]any) error {
	mode := GeminiFamilyContractMode(name)
	if mode == "" {
		return nil
	}
	if len(contractReferences(body["audio_reference[]"])) > 0 || contractText(body["first_frame_url"]) != "" || contractText(body["last_frame_url"]) != "" {
		return fmt.Errorf("此 Gemini 端点不支持参考音频或首尾帧，请改用普通参考图片或视频")
	}
	if mode != "reference-to-video" && len(contractReferences(body["input_reference[]"])) > 0 {
		return fmt.Errorf("此 Gemini 端点只接受一段源视频，不支持参考图片")
	}
	if mode == "upscale" && contractText(body["prompt"]) != "" {
		return fmt.Errorf("此 Gemini 视频放大端点不接受提示词，请清空后重试")
	}
	return nil
}

var geminiReferencePlaceholderPattern = regexp.MustCompile(`<(IMAGE_REF|VIDEO_REF)_([0-9]+)>`)

// ValidateGeminiFamilyInput validates the final provider payload, after overrides.
func ValidateGeminiFamilyInput(name string, input map[string]any) error {
	mode := GeminiFamilyContractMode(name)
	if mode == "" {
		return nil
	}
	allowed := map[string]bool{"resolution": true}
	if mode != "upscale" {
		allowed["prompt"] = true
	}
	if mode == "reference-to-video" {
		allowed["image_urls"], allowed["reference_video_urls"], allowed["aspect_ratio"] = true, true, true
	} else {
		allowed["video_url"] = true
	}
	if mode == "extend" || mode == "reference-to-video" {
		allowed["duration"] = true
	}
	for key := range input {
		if !allowed[key] {
			return fmt.Errorf("此 Gemini 端点的参数 %s 尚未适配", key)
		}
	}
	if mode != "upscale" {
		prompt, ok := input["prompt"].(string)
		if !ok || strings.TrimSpace(prompt) == "" {
			return fmt.Errorf("此 Gemini 端点需要有效提示词")
		}
	}
	if mode == "upscale" && contractText(input["prompt"]) != "" {
		return fmt.Errorf("此 Gemini 视频放大端点不接受提示词")
	}
	resolution := contractText(input["resolution"])
	if resolution != "720p" && resolution != "1080p" && resolution != "4k" && !(mode != "upscale" && resolution == "360p") {
		return fmt.Errorf("此 Gemini 端点不支持当前分辨率")
	}
	if mode == "reference-to-video" {
		images, err := geminiFamilyURLList(input["image_urls"])
		if err != nil {
			return err
		}
		videos, err := geminiFamilyURLList(input["reference_video_urls"])
		if err != nil {
			return err
		}
		if len(images) > 10 || len(videos) > 3 || len(images)+len(videos) == 0 {
			return fmt.Errorf("Gemini 全能参考需要至少一份素材，最多 10 张图片和 3 段视频")
		}
		if ratio := contractText(input["aspect_ratio"]); ratio != "16:9" && ratio != "9:16" {
			return fmt.Errorf("Gemini 全能参考仅支持 16:9 或 9:16 比例")
		}
		for _, item := range geminiReferencePlaceholderPattern.FindAllStringSubmatch(contractText(input["prompt"]), -1) {
			index, err := strconv.Atoi(item[2])
			count := len(images)
			if item[1] == "VIDEO_REF" {
				count = len(videos)
			}
			if err != nil || index >= count {
				return fmt.Errorf("提示词中的 %s 没有对应参考素材，请按添加顺序从 0 编号", item[0])
			}
		}
	} else {
		video, ok := input["video_url"].(string)
		if !ok || strings.TrimSpace(video) == "" {
			return fmt.Errorf("此 Gemini 端点需要且只接受一段源视频")
		}
	}
	if mode == "extend" || mode == "reference-to-video" {
		duration, err := strconv.ParseFloat(contractText(input["duration"]), 64)
		maximum := 15.0
		if mode == "extend" {
			maximum = 10
		}
		if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 3 || duration > maximum || duration != math.Trunc(duration) {
			return fmt.Errorf("此 Gemini 端点生成时长必须为 3～%.0f 秒的整数", maximum)
		}
	} else if _, exists := input["duration"]; exists {
		return fmt.Errorf("此 Gemini 端点输出时长随源视频确定，请勿设置生成时长")
	}
	return nil
}

func geminiFamilyURLList(value any) ([]string, error) {
	values := []string{}
	switch items := value.(type) {
	case nil:
		return values, nil
	case []string:
		values = items
	case []any:
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("Gemini 参考素材必须为地址列表")
			}
			values = append(values, text)
		}
	default:
		return nil, fmt.Errorf("Gemini 参考素材必须为地址列表")
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("Gemini 参考素材地址不能为空")
		}
	}
	return values, nil
}
