package service

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

var motionImageFormats = []string{"jpeg", "png", "webp"}
var motionVideoFormats = []string{"mp4", "mov", "webm"}

var motionContentTypes = map[string]string{
	"jpeg": "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
	"mp4":  "video/mp4",
	"mov":  "video/quicktime",
	"webm": "video/webm",
}

type MotionVideoSource struct {
	Seconds float64
	input   map[string]any
	files   []motionSourceFile
	hasSlot bool
}

type motionSourceFile struct {
	field string
	file  *os.File
	size  int64
	info  motionMediaInfo
}

type motionMediaInfo struct {
	format  string
	width   int
	height  int
	seconds float64
	fps     float64
}

// PrepareMotionVideoSource snapshots and checks the two provider inputs before
// quoting. Stage sends the exact bytes that were measured.
func PrepareMotionVideoSource(ctx context.Context, channel model.ModelChannel, name string, body []byte) (*MotionVideoSource, error) {
	policy, configured := configuredVideoPolicy(channel, name)
	if !configured || policy.Mode != model.VideoPolicyModeMotionTransfer {
		return nil, safeMessageError{message: "此模型未配置动作迁移模板"}
	}
	entry := loadMediaContract(channel, name)
	if entry.Description.Status != "ready" {
		return nil, safeMessageError{message: "动作迁移模型规范尚未就绪"}
	}
	source := &MotionVideoSource{}
	if json.Unmarshal(body, &source.input) != nil || entry.Schema.Validate(source.input) != nil {
		return nil, safeMessageError{message: "动作迁移参数不符合官方规范"}
	}
	if err := validateVideoPolicyInput(entry.Description, policy, source.input); err != nil {
		return nil, safeMessageError{message: err.Error()}
	}
	select {
	case videoProbeSlots <- struct{}{}:
		source.hasSlot = true
	default:
		return nil, safeMessageError{message: "媒体核验繁忙，请稍后重试"}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for _, group := range videoMediaGroups(policy) {
		if group.limits == nil {
			continue
		}
		label := "角色图"
		if group.role == "videos" {
			label = "驱动视频"
		}
		field := entry.Description.Bindings[group.role].Name
		file, err := readMotionMedia(ctx, group.role, field, contractText(source.input[field]), *group.limits)
		if err != nil {
			source.Close()
			return nil, safeMessageError{message: fmt.Sprintf("%s核验失败：%s", label, err)}
		}
		source.files = append(source.files, file)
		if group.role == "videos" {
			source.Seconds = file.info.seconds
		}
	}
	return source, nil
}

func (source *MotionVideoSource) Close() {
	for _, media := range source.files {
		media.close()
	}
	source.files = nil
	if source.hasSlot {
		<-videoProbeSlots
		source.hasSlot = false
	}
}

func (media motionSourceFile) close() {
	media.file.Close()
	os.Remove(media.file.Name())
}

func (source *MotionVideoSource) Stage(ctx context.Context, channel model.ModelChannel) ([]byte, error) {
	if len(source.files) != 2 {
		return nil, fmt.Errorf("核验后的动作迁移素材已不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	input := make(map[string]any, len(source.input))
	for key, value := range source.input {
		input[key] = value
	}
	for _, media := range source.files {
		format := media.info.format
		staged, err := uploadFalMediaFile(ctx, channel, media.file, media.size, "motion-source."+format, motionContentTypes[format])
		if err != nil {
			return nil, err
		}
		input[media.field] = staged
	}
	return json.Marshal(input)
}

func readMotionMedia(ctx context.Context, role, field, value string, limits model.VideoPolicyMediaLimits) (_ motionSourceFile, err error) {
	reader, err := openVideoPolicyMedia(ctx, role, value, limits.MaxBytes)
	if err != nil {
		return motionSourceFile{}, err
	}
	defer reader.Close()
	file, err := os.CreateTemp("", "canvas-motion-source-*")
	if err != nil {
		return motionSourceFile{}, fmt.Errorf("无法创建素材核验临时文件")
	}
	defer func() {
		if err != nil {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	size, err := io.Copy(file, io.LimitReader(reader, limits.MaxBytes+1))
	if err != nil || size == 0 || size > limits.MaxBytes {
		return motionSourceFile{}, fmt.Errorf("素材无法读取或超过 %d 字节", limits.MaxBytes)
	}
	info, err := probeMotionMedia(ctx, file, role)
	if err != nil {
		return motionSourceFile{}, err
	}
	if err = validateMotionMedia(info, role, limits); err != nil {
		return motionSourceFile{}, err
	}
	return motionSourceFile{field: field, file: file, size: size, info: info}, nil
}

func validateMotionMedia(info motionMediaInfo, role string, limits model.VideoPolicyMediaLimits) error {
	formats := motionImageFormats
	if role == "videos" {
		formats = motionVideoFormats
	}
	if len(limits.Formats) > 0 {
		formats = limits.Formats
	}
	if !slices.Contains(formats, info.format) {
		return fmt.Errorf("素材格式不符，支持 %s", strings.Join(formats, "、"))
	}
	short, long := min(info.width, info.height), max(info.width, info.height)
	if short <= 0 || short < limits.MinSide || limits.MaxShortSide > 0 && short > limits.MaxShortSide ||
		limits.MaxLongSide > 0 && long > limits.MaxLongSide {
		return fmt.Errorf("素材尺寸 %d × %d 不符合限制", info.width, info.height)
	}
	if role == "videos" && (!validVideoPolicyDuration(info.seconds) || info.seconds < limits.MinSeconds ||
		info.seconds > limits.MaxSeconds || info.seconds > limits.TotalSeconds) {
		return fmt.Errorf("驱动视频时长不符合限制")
	}
	if role == "videos" && (limits.MinFPS > 0 || limits.MaxFPS > 0) &&
		(!validVideoPolicyDuration(info.fps) || info.fps < limits.MinFPS || limits.MaxFPS > 0 && info.fps > limits.MaxFPS) {
		return fmt.Errorf("视频帧率不符合限制")
	}
	return nil
}

func probeMotionMedia(ctx context.Context, file *os.File, role string) (motionMediaInfo, error) {
	formats := "mov,matroska,webm"
	if role == "images" {
		sample := make([]byte, 512)
		length, _ := file.ReadAt(sample, 0)
		if http.DetectContentType(sample[:length]) != "image/webp" {
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return motionMediaInfo{}, fmt.Errorf("无法读取角色图")
			}
			shape, format, err := image.DecodeConfig(file)
			if err != nil {
				return motionMediaInfo{}, fmt.Errorf("无法读取角色图的格式或尺寸")
			}
			return motionMediaInfo{format: format, width: shape.Width, height: shape.Height}, nil
		}
		formats = "webp_pipe"
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe",
		"-format_whitelist", formats, "-select_streams", "V:0",
		"-show_entries", "stream=width,height,codec_name,avg_frame_rate:format=format_name,duration:format_tags=major_brand",
		"-of", "json", file.Name()).Output()
	if err != nil {
		return motionMediaInfo{}, fmt.Errorf("无法读取素材格式、尺寸或时长")
	}
	var result struct {
		Streams []struct {
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Codec     string `json:"codec_name"`
			FrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
		Format struct {
			Name     string            `json:"format_name"`
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Streams) != 1 {
		return motionMediaInfo{}, fmt.Errorf("文件缺少可读取的画面")
	}
	stream := result.Streams[0]
	info := motionMediaInfo{width: stream.Width, height: stream.Height}
	if role == "images" && stream.Codec == "webp" {
		info.format = "webp"
		return info, nil
	}
	info.seconds, _ = strconv.ParseFloat(result.Format.Duration, 64)
	if numerator, denominator, ok := strings.Cut(stream.FrameRate, "/"); ok {
		frames, frameErr := strconv.ParseFloat(numerator, 64)
		seconds, secondsErr := strconv.ParseFloat(denominator, 64)
		if frameErr == nil && secondsErr == nil && validVideoPolicyDuration(seconds) {
			info.fps = frames / seconds
		}
	}
	brand := strings.ToLower(strings.TrimSpace(result.Format.Tags["major_brand"]))
	switch {
	case strings.Contains(result.Format.Name, "matroska") && slices.Contains([]string{"vp8", "vp9", "av1"}, stream.Codec):
		info.format = "webm"
	case strings.Contains(result.Format.Name, "mov") && brand == "qt":
		info.format = "mov"
	case strings.Contains(result.Format.Name, "mp4") && brand != "" && !strings.HasPrefix(brand, "3g") && !strings.HasPrefix(brand, "mjp"):
		info.format = "mp4"
	}
	return info, nil
}
