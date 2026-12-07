package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

const seedAudioVideoTranslation = "bytedance/seed-audio-1.5/video-translation"

func IsSeedAudioVideoTranslation(name string) bool {
	return name == seedAudioVideoTranslation
}

func prepareSeedAudioTranslationInput(channel model.ModelChannel, body map[string]any) (map[string]any, error) {
	for key := range body {
		switch key {
		case "model", "video_reference[]", "target_language":
		default:
			return nil, fmt.Errorf("视频翻译仅接受一段源视频与目标语言")
		}
	}
	videos, ok := body["video_reference[]"].([]any)
	if !ok || len(videos) != 1 {
		return nil, fmt.Errorf("请添加一段源视频")
	}
	source, ok := videos[0].(string)
	if !ok || strings.TrimSpace(source) == "" {
		return nil, fmt.Errorf("源视频地址无效")
	}
	language, ok := body["target_language"].(string)
	if !ok || strings.TrimSpace(language) == "" {
		return nil, fmt.Errorf("请选择目标语言")
	}
	entry := loadMediaContract(channel, seedAudioVideoTranslation)
	if entry.Description.Status != "ready" || entry.Schema == nil {
		return nil, fmt.Errorf("视频翻译规范尚未就绪：%s", entry.Description.Reason)
	}
	input := map[string]any{"video_url": strings.TrimSpace(source), "target_language": language}
	if err := entry.Schema.Validate(input); err != nil {
		return nil, fmt.Errorf("视频翻译参数不符合官方规范：%s", contractValidationMessage(err))
	}
	return input, nil
}

type SeedAudioTranslationSource struct {
	Seconds float64
	file    string
	cleanup func()
	input   map[string]any
	mov     bool
}

// PrepareSeedAudioTranslationSource measures a private temporary copy. The
// submission uploads this exact file so a mutable source URL cannot change the
// media between quoting and inference.
func PrepareSeedAudioTranslationSource(ctx context.Context, channel model.ModelChannel, body []byte) (*SeedAudioTranslationSource, error) {
	fail := func(message string) (*SeedAudioTranslationSource, error) {
		return nil, safeMessageError{message: message}
	}
	if !officialFalBillingChannel(channel) {
		return fail("视频翻译需要 Fal 官方 HTTPS 渠道")
	}
	var input map[string]any
	if json.Unmarshal(body, &input) != nil {
		return fail("视频翻译参数无法解析")
	}
	source, _ := input["video_url"].(string)
	address, err := url.Parse(source)
	if err != nil || address.Host == "" || address.User != nil || address.Fragment != "" ||
		(address.Scheme != "https" && address.Scheme != "http") {
		return fail("源视频必须使用可读取的 HTTP 或 HTTPS 地址")
	}
	select {
	case videoProbeSlots <- struct{}{}:
	default:
		return fail("视频核验繁忙，请稍后重试")
	}
	releaseSlot := func() { <-videoProbeSlots }
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	file, cleanup, err := downloadVideoForProbe(ctx, SafeProxyHTTPClient(), source, 200<<20)
	if err != nil {
		releaseSlot()
		return fail(err.Error())
	}
	release := func() {
		cleanup()
		releaseSlot()
	}
	duration, mov, err := probeSeedAudioTranslationVideo(ctx, file)
	if err != nil {
		release()
		return fail(err.Error())
	}
	return &SeedAudioTranslationSource{Seconds: duration, file: file, cleanup: release, input: input, mov: mov}, nil
}

func (source *SeedAudioTranslationSource) Close() {
	source.cleanup()
}

func (source *SeedAudioTranslationSource) Stage(ctx context.Context, channel model.ModelChannel) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	file, err := os.Open(source.file)
	if err != nil {
		return nil, fmt.Errorf("核验后的源视频已不可用")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("无法读取核验后的源视频大小")
	}
	filename, contentType := "source.mp4", "video/mp4"
	if source.mov {
		filename, contentType = "source.mov", "video/quicktime"
	}
	staged, err := uploadFalMediaFile(ctx, channel, file, info.Size(), filename, contentType)
	if err != nil {
		return nil, err
	}
	source.input["video_url"] = staged
	return json.Marshal(source.input)
}

type seedAudioVideoProbe struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		FrameRate string `json:"avg_frame_rate"`
	} `json:"streams"`
}

func probeSeedAudioTranslationVideo(ctx context.Context, file string) (float64, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe",
		"-format_whitelist", "mov", "-select_streams", "V:0",
		"-show_entries", "stream=width,height,avg_frame_rate:format=duration:format_tags=major_brand", "-of", "json", file).Output()
	if err != nil {
		return 0, false, fmt.Errorf("无法读取源视频，请使用 MP4 或 MOV")
	}
	var result seedAudioVideoProbe
	if json.Unmarshal(data, &result) != nil {
		return 0, false, fmt.Errorf("无法核验源视频")
	}
	return validateSeedAudioTranslationVideo(result)
}

func validateSeedAudioTranslationVideo(result seedAudioVideoProbe) (float64, bool, error) {
	brand := strings.ToLower(strings.TrimSpace(result.Format.Tags["major_brand"]))
	if len(result.Streams) == 0 || strings.HasPrefix(brand, "3g") || strings.HasPrefix(brand, "mjp") {
		return 0, false, fmt.Errorf("文件必须包含有效的 MP4 或 MOV 视频画面")
	}
	duration, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || duration < 4 || duration > 360 {
		return 0, false, fmt.Errorf("源视频时长须为 4～360 秒")
	}
	video := result.Streams[0]
	numerator, denominator, _ := strings.Cut(video.FrameRate, "/")
	num, numErr := strconv.ParseFloat(numerator, 64)
	den, denErr := strconv.ParseFloat(denominator, 64)
	fps := num / den
	if numErr != nil || denErr != nil || den <= 0 || math.IsNaN(fps) || fps < 12 || fps > 60 {
		return 0, false, fmt.Errorf("源视频帧率须为 12～60 fps")
	}
	ratio := float64(video.Width) / float64(video.Height)
	pixels := float64(video.Width) * float64(video.Height)
	if video.Width <= 0 || video.Height <= 0 || ratio < 0.4 || ratio > 2.5 || pixels < 172800 || pixels > 2086876 {
		return 0, false, fmt.Errorf("源视频画面宽高比须为 0.4～2.5，总像素须为 172800～2086876")
	}
	return duration, brand == "qt", nil
}
