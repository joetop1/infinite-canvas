package service

import (
	"fmt"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

const nanoBanana21Edit = "google/nano-banana-2.1/edit"
const nanoBanana21EditMaxImages = 14

func IsFalNanoBanana21Edit(channel model.ModelChannel, name string) bool {
	id, _, _ := strings.Cut(name, "?")
	return IsFalChannel(channel) && id == nanoBanana21Edit
}

func checkNanoBanana21ImageOnly(input map[string]any) error {
	for _, key := range []string{"video_url", "video_reference[]", "pdf_url", "audio_reference[]", "first_frame_url", "last_frame_url"} {
		if contractText(input[key]) != "" {
			return fmt.Errorf("画布中的 Nano Banana 2.1 Edit 目前只接收参考图片")
		}
	}
	return nil
}

func nanoBanana21Resolution(quality, size string) string {
	switch strings.ToLower(quality) {
	case "low":
		return "1K"
	case "medium":
		return "2K"
	case "high":
		return "4K"
	}
	// Auto follows the canvas presets when a size already specifies 2K or 4K.
	switch strings.ToLower(size) {
	case "2048x2048", "2048x1152", "1152x2048", "3136x1344":
		return "2K"
	case "3840x2160", "2160x3840", "6272x2688":
		return "4K"
	default:
		return ""
	}
}
