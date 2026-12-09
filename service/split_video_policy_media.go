package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

var splitVideoAudioFormats = []string{"mp3", "wav"}

// SplitVideoPolicyMedia owns the verified video bytes used for both precharge and submission.
type SplitVideoPolicyMedia struct {
	SourceSeconds     float64
	InputVideoSeconds float64
	input             map[string]any
	files             []motionSourceFile
	sourceField       string
	referenceField    string
	hasSlot           bool
}

func PrepareSplitVideoPolicyMedia(ctx context.Context, channel model.ModelChannel, name string, body []byte) (_ *SplitVideoPolicyMedia, prepareErr error) {
	policy, configured := configuredVideoPolicy(channel, name)
	if !configured || !IsSplitVideoPolicyMode(policy.Mode) {
		return nil, safeMessageError{message: "此模型未配置输入视频与成片分项计费"}
	}
	entry := loadMediaContract(channel, name)
	if entry.Description.Status != "ready" || entry.Description.Mode != policy.Mode {
		return nil, safeMessageError{message: "视频模型规范尚未就绪"}
	}
	media := &SplitVideoPolicyMedia{
		sourceField:    entry.Description.Bindings["source_video"].Name,
		referenceField: entry.Description.Bindings["videos"].Name,
	}
	if json.Unmarshal(body, &media.input) != nil || entry.Schema.Validate(media.input) != nil {
		return nil, safeMessageError{message: "实际提交的素材参数不符合官方规范"}
	}
	if err := validateVideoPolicyInput(entry.Description, policy, media.input); err != nil {
		return nil, safeMessageError{message: err.Error()}
	}
	select {
	case videoProbeSlots <- struct{}{}:
		media.hasSlot = true
	default:
		return nil, safeMessageError{message: "媒体核验繁忙，请稍后重试"}
	}
	defer func() {
		if prepareErr != nil {
			media.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := media.verify(ctx, policy, entry.Description, readMotionMedia, probeVideoPolicyMediaWithinSlot); err != nil {
		return nil, safeMessageError{message: err.Error()}
	}
	return media, nil
}

func (media *SplitVideoPolicyMedia) verify(
	ctx context.Context,
	policy model.VideoModelPolicy,
	contract model.MediaContract,
	snapshot func(context.Context, string, string, string, model.VideoPolicyMediaLimits) (motionSourceFile, error),
	probe func(context.Context, string, string, int64, []string) (float64, error),
) error {
	for _, group := range videoMediaGroups(policy) {
		if group.limits == nil {
			continue
		}
		limits := *group.limits
		field := contract.Bindings[group.role].Name
		isVideo := group.role == "videos" || group.role == "source_video"
		var groupSeconds float64
		for index, value := range videoPolicyReferences(contract, group, media.input) {
			var seconds float64
			var err error
			if isVideo {
				var file motionSourceFile
				file, err = snapshot(ctx, "videos", field, value, limits)
				if err == nil {
					media.files = append(media.files, file)
					seconds = file.info.seconds
				}
			} else if group.role == "images" {
				var image motionSourceFile
				image, err = snapshot(ctx, group.role, field, value, limits)
				if err == nil {
					image.close()
				}
			} else {
				formats := limits.Formats
				if len(formats) == 0 {
					formats = splitVideoAudioFormats
				}
				seconds, err = probe(ctx, group.role, value, limits.MaxBytes, formats)
			}
			if err != nil {
				return fmt.Errorf("第 %d 份%s核验失败：%w", index+1, mediaRoleLabel(group.role), err)
			}
			if group.role != "images" && (!validVideoPolicyDuration(seconds) || seconds < limits.MinSeconds || seconds > limits.MaxSeconds) {
				return fmt.Errorf("第 %d 份%s时长不符合限制", index+1, mediaRoleLabel(group.role))
			}
			groupSeconds += seconds
			if groupSeconds > limits.TotalSeconds+1e-9 {
				return fmt.Errorf("%s总时长不能超过 %g 秒", mediaRoleLabel(group.role), limits.TotalSeconds)
			}
			if isVideo {
				media.InputVideoSeconds += seconds
				if media.InputVideoSeconds > policy.VideoTotalSeconds+1e-9 {
					return fmt.Errorf("原视频与参考视频合计不能超过 %g 秒", policy.VideoTotalSeconds)
				}
			}
		}
		if group.role == "source_video" {
			media.SourceSeconds = groupSeconds
		}
	}
	media.InputVideoSeconds = min(media.InputVideoSeconds, policy.VideoTotalSeconds)
	return nil
}

func (media *SplitVideoPolicyMedia) Stage(ctx context.Context, channel model.ModelChannel) ([]byte, error) {
	return media.stage(ctx, channel, uploadFalMediaFile)
}

func (media *SplitVideoPolicyMedia) stage(ctx context.Context, channel model.ModelChannel, upload func(context.Context, model.ModelChannel, *os.File, int64, string, string) (string, error)) ([]byte, error) {
	if !media.hasSlot || !officialFalBillingChannel(channel) {
		return nil, fmt.Errorf("核验后的视频素材已不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	input := make(map[string]any, len(media.input))
	for key, value := range media.input {
		input[key] = value
	}
	var references []string
	for _, file := range media.files {
		format := file.info.format
		staged, err := upload(ctx, channel, file.file, file.size, "verified-video."+format, motionContentTypes[format])
		if err != nil {
			return nil, err
		}
		if file.field == media.sourceField {
			input[media.sourceField] = staged
		} else {
			references = append(references, staged)
		}
	}
	if len(references) > 0 {
		input[media.referenceField] = references
	}
	return json.Marshal(input)
}

func (media *SplitVideoPolicyMedia) Close() {
	for _, file := range media.files {
		file.close()
	}
	media.files = nil
	if media.hasSlot {
		<-videoProbeSlots
		media.hasSlot = false
	}
}
