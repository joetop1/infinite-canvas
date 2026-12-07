package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type geminiVideoMetadata struct {
	Duration      float64
	Width, Height int
}

var videoProbeSlots = make(chan struct{}, 2)

// The final provider URLs are checked inside the durable submission callback,
// after staging and reservation, and before any model request is sent.
func ValidateGeminiVideoInputs(ctx context.Context, name string, input map[string]any) error {
	return validateGeminiVideoInputsWithProbe(ctx, name, input, probeGeminiVideo)
}

func validateGeminiVideoInputsWithProbe(ctx context.Context, name string, input map[string]any, probe func(context.Context, string) (geminiVideoMetadata, error)) error {
	mode := GeminiFamilyContractMode(name)
	if mode == "" {
		return nil
	}
	if err := ValidateGeminiFamilyInput(name, input); err != nil {
		return err
	}
	videos := contractReferences(input["video_url"])
	if mode == "reference-to-video" {
		videos = contractReferences(input["reference_video_urls"])
	}
	seen := map[string]bool{}
	for i, value := range videos {
		if seen[value] {
			continue
		}
		seen[value] = true
		meta, err := probe(ctx, value)
		if err != nil {
			return fmt.Errorf("第 %d 段视频核验失败：%w", i+1, err)
		}
		if math.IsNaN(meta.Duration) || math.IsInf(meta.Duration, 0) || meta.Duration <= 0 || meta.Width <= 0 || meta.Height <= 0 {
			return fmt.Errorf("无法确认源视频的实际时长或尺寸，尚未调用模型")
		}
		if mode != "extend" && meta.Duration > 15 {
			return fmt.Errorf("此 Gemini 端点每段源视频最长 15 秒，尚未调用模型")
		}
		if mode == "upscale" {
			width, height := meta.Width, meta.Height
			if width < height {
				width, height = height, width
			}
			source := ""
			switch {
			case width == 640 && height == 360:
				source = "360p"
			case width == 1280 && height == 720:
				source = "720p"
			case width == 1920 && height == 1080:
				source = "1080p"
			}
			target := contractText(input["resolution"])
			allowed := source == "360p" && (target == "720p" || target == "1080p") || source == "720p" && (target == "1080p" || target == "4k") || source == "1080p" && target == "4k"
			if !allowed {
				return fmt.Errorf("视频放大仅支持已核价的 360p→720p/1080p、720p→1080p/4K、1080p→4K，请检查原片尺寸和目标分辨率")
			}
		}
	}
	return nil
}

func probeGeminiVideo(ctx context.Context, value string) (geminiVideoMetadata, error) {
	select {
	case videoProbeSlots <- struct{}{}:
		defer func() { <-videoProbeSlots }()
	default:
		return geminiVideoMetadata{}, fmt.Errorf("视频核验繁忙，请稍后重试")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	file, cleanup, err := downloadVideoForProbe(ctx, SafeProxyHTTPClient(), value, 200<<20)
	if err != nil {
		return geminiVideoMetadata{}, err
	}
	defer cleanup()
	probeCtx, probeCancel := context.WithTimeout(ctx, 15*time.Second)
	defer probeCancel()
	data, err := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,matroska,webm", "-select_streams", "v:0", "-show_entries", "stream=width,height:format=duration", "-of", "json", file).Output()
	if err != nil {
		return geminiVideoMetadata{}, fmt.Errorf("无法读取视频，请使用可下载的 MP4、MOV 或 WebM 文件")
	}
	var result struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Streams) == 0 {
		return geminiVideoMetadata{}, fmt.Errorf("文件没有可用的视频画面")
	}
	duration, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil {
		return geminiVideoMetadata{}, fmt.Errorf("无法确定视频实际长度")
	}
	return geminiVideoMetadata{duration, result.Streams[0].Width, result.Streams[0].Height}, nil
}

// ffprobe only sees a local bounded file; remote addresses always use the SSRF
// protected client, including redirects. No credentials are sent to media hosts.
func downloadVideoForProbe(ctx context.Context, client *http.Client, value string, limit int64) (string, func(), error) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", nil, fmt.Errorf("视频必须使用可匿名读取的网络直链")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, value, nil)
	if err != nil {
		return "", nil, fmt.Errorf("视频地址无效")
	}
	response, err := client.Do(request)
	if err != nil {
		return "", nil, fmt.Errorf("源视频下载失败或超时，尚未调用模型")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > limit || strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/html") {
		return "", nil, fmt.Errorf("源视频不可下载或超过 200MB，尚未调用模型")
	}
	file, err := os.CreateTemp("", "canvas-video-probe-*")
	if err != nil {
		return "", nil, fmt.Errorf("无法创建视频核验临时文件")
	}
	cleanup := func() { _ = os.Remove(file.Name()) }
	n, copyErr := io.Copy(file, io.LimitReader(response.Body, limit+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n == 0 || n > limit {
		cleanup()
		return "", nil, fmt.Errorf("源视频读取失败、为空或超过 200MB，尚未调用模型")
	}
	return file.Name(), cleanup, nil
}
