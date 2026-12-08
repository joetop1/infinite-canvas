package service

import (
	"context"
	"encoding/base64"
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

	"github.com/tigerowo/infinite-canvas/model"
)

func configuredVideoPolicy(channel model.ModelChannel, name string) (model.VideoModelPolicy, bool) {
	policy, ok := channel.VideoPolicies[name]
	return policy, ok
}

type videoMediaGroup struct {
	role   string
	fields []string
	limits *model.VideoPolicyMediaLimits
}

func videoMediaGroups(policy model.VideoModelPolicy) []videoMediaGroup {
	return []videoMediaGroup{
		{"images", []string{"images", "first_frame", "last_frame"}, policy.Images},
		{"videos", []string{"videos"}, policy.Videos},
		{"audios", []string{"audios"}, policy.Audios},
	}
}

func applyVideoPolicyToContract(contract *model.MediaContract, policy model.VideoModelPolicy) error {
	if policy.Mode == model.VideoPolicyModeMotionTransfer {
		image, video := contract.Bindings["images"], contract.Bindings["videos"]
		if contract.Capability != "video" || image.Type != "string" || !image.Required || video.Type != "string" || !video.Required {
			return fmt.Errorf("此模板需要官方规范提供单张必填角色图和单段必填驱动视频")
		}
		for role, field := range contract.Bindings {
			if role != "images" && role != "videos" && field.Required {
				return fmt.Errorf("官方规范还要求填写 %s，当前动作迁移模板无法映射", field.Name)
			}
		}
		image.MaxItems, video.MaxItems = 1, 1
		contract.Bindings = map[string]model.MediaContractField{"images": image, "videos": video}
		contract.RequiresReference = true
		contract.MaxReferences = 2
		contract.MediaLimits = map[string]model.VideoPolicyMediaLimits{"images": *policy.Images, "videos": *policy.Videos}
		contract.Mode = policy.Mode
		contract.PrechargeBasis = policy.PrechargeBasis
		contract.OutputDurationOffsetSeconds = policy.OutputDurationOffsetSeconds
		return nil
	}
	if contract.Capability != "video" || contract.Bindings["duration"].Name == "" || contract.Bindings["resolution"].Name == "" {
		return fmt.Errorf("此规则需要官方视频规范提供时长和分辨率字段")
	}
	if policy.AutoOutputSeconds > 0 {
		duration := contract.Bindings["duration"]
		if duration.Max != nil && *duration.Max > policy.AutoOutputSeconds {
			return fmt.Errorf("自动时长预扣上限低于官方时长上限")
		}
		for _, value := range duration.Values {
			if seconds, err := strconv.ParseFloat(contractText(value), 64); err == nil && seconds > policy.AutoOutputSeconds {
				return fmt.Errorf("自动时长预扣上限低于官方时长档位")
			}
		}
	}
	contract.AutoOutputSeconds = policy.AutoOutputSeconds
	contract.VideoInputMultiplier = policy.VideoInputMultiplier
	contract.MediaLimits = make(map[string]model.VideoPolicyMediaLimits)
	if field := contract.Bindings["audio"]; field.Name != "" {
		contract.NativeAudio = true
	}
	// Some providers expose only a default automatic aspect ratio for image input.
	// Do not publish it as an arbitrary choice when no other allowed value is listed.
	if ratio := contract.Bindings["ratio"]; contractText(ratio.Default) == "auto" && (len(ratio.Values) == 0 || len(ratio.Values) == 1 && contractText(ratio.Values[0]) == "auto") {
		delete(contract.Bindings, "ratio")
	}
	for _, group := range videoMediaGroups(policy) {
		for _, role := range group.fields {
			field, ok := contract.Bindings[role]
			if !ok {
				continue
			}
			if group.limits == nil {
				return fmt.Errorf("请配置%s的素材限制", mediaRoleLabel(group.role))
			}
			if field.MaxItems == 0 || group.limits.MaxItems < field.MaxItems {
				field.MaxItems = group.limits.MaxItems
			}
			contract.Bindings[role] = field
			contract.MediaLimits[group.role] = *group.limits
		}
	}
	return nil
}

func videoPolicyReferences(contract model.MediaContract, group videoMediaGroup, input map[string]any) []string {
	var values []string
	seen := map[string]bool{}
	for _, role := range group.fields {
		name := contract.Bindings[role].Name
		if name != "" && !seen[name] {
			seen[name] = true
			values = append(values, contractReferences(input[name])...)
		}
	}
	return values
}

func validateVideoPolicyInput(contract model.MediaContract, policy model.VideoModelPolicy, input map[string]any) error {
	if policy.Mode == model.VideoPolicyModeMotionTransfer {
		for _, role := range []string{"images", "videos"} {
			value, _ := input[contract.Bindings[role].Name].(string)
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("动作迁移需要一张角色图和一段驱动视频")
			}
		}
		return nil
	}
	if task := contractText(input["task"]); task != "" && task != "reference" {
		return fmt.Errorf("此计费配置仅支持常规参考生成")
	}
	if ratio := contractText(input["aspect_ratio"]); ratio != "" && ratio != "auto" && contract.Bindings["ratio"].Name == "" {
		return fmt.Errorf("此模型的宽高比由输入素材自动决定")
	}
	for _, group := range videoMediaGroups(policy) {
		values := videoPolicyReferences(contract, group, input)
		if len(values) != 0 && (group.limits == nil || len(values) > group.limits.MaxItems) {
			return fmt.Errorf("实际提交的%s数量超过已配置限制", mediaRoleLabel(group.role))
		}
	}
	return nil
}

func checkVideoPolicyMedia(ctx context.Context, entry *mediaContractEntry, policy model.VideoModelPolicy, input map[string]any) error {
	if err := entry.Schema.Validate(input); err != nil {
		return fmt.Errorf("实际提交的素材参数不符合官方规范")
	}
	if err := validateVideoPolicyInput(entry.Description, policy, input); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	return verifyVideoPolicyMedia(ctx, entry.Description, policy, input, probeVideoPolicyMedia)
}

func verifyVideoPolicyMedia(ctx context.Context, contract model.MediaContract, policy model.VideoModelPolicy, input map[string]any, probe func(context.Context, string, string, int64) (float64, error)) error {
	for _, group := range videoMediaGroups(policy) {
		if group.limits == nil {
			continue
		}
		limits := *group.limits
		var total float64
		read := map[string]float64{}
		for index, value := range videoPolicyReferences(contract, group, input) {
			seconds, ok := read[value]
			if !ok {
				var err error
				seconds, err = probe(ctx, group.role, value, limits.MaxBytes)
				if err != nil {
					return fmt.Errorf("第 %d 份%s核验失败：%w", index+1, mediaRoleLabel(group.role), err)
				}
				read[value] = seconds
			}
			if group.role != "images" && (!validVideoPolicyDuration(seconds) || seconds < limits.MinSeconds || limits.MaxSeconds > 0 && seconds > limits.MaxSeconds) {
				return fmt.Errorf("第 %d 份%s时长不符合限制", index+1, mediaRoleLabel(group.role))
			}
			total += seconds
			if limits.TotalSeconds > 0 && total > limits.TotalSeconds+1e-9 {
				return fmt.Errorf("%s总时长超过 %g 秒", mediaRoleLabel(group.role), limits.TotalSeconds)
			}
		}
	}
	return nil
}

func validVideoPolicyDuration(seconds float64) bool {
	return seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0)
}

func probeVideoPolicyMedia(ctx context.Context, role, value string, maxBytes int64) (float64, error) {
	select {
	case videoProbeSlots <- struct{}{}:
		defer func() { <-videoProbeSlots }()
	default:
		return 0, fmt.Errorf("媒体核验繁忙，请稍后重试")
	}
	reader, err := openVideoPolicyMedia(ctx, role, value, maxBytes)
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	var destination io.Writer = io.Discard
	var file *os.File
	if role != "images" {
		file, err = os.CreateTemp("", "canvas-media-probe-*")
		if err != nil {
			return 0, fmt.Errorf("无法创建媒体核验临时文件")
		}
		defer os.Remove(file.Name())
		destination = file
	}
	n, err := io.Copy(destination, io.LimitReader(reader, maxBytes+1))
	if file != nil {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil || n == 0 || n > maxBytes {
		return 0, fmt.Errorf("素材无法读取或超过 %d 字节", maxBytes)
	}
	if file == nil {
		return 0, nil
	}
	formats, stream := "mov,matroska,webm", "V:0"
	if role == "audios" {
		formats, stream = "mp3,wav,flac,ogg,aac,mov,matroska,webm", "a:0"
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", formats,
		"-select_streams", stream, "-show_entries", "stream=index:format=duration", "-of", "json", file.Name()).Output()
	if err != nil {
		return 0, fmt.Errorf("无法核验媒体格式或时长")
	}
	var result struct {
		Streams []struct {
			Index int `json:"index"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Streams) != 1 {
		return 0, fmt.Errorf("文件缺少可读取的媒体轨道")
	}
	seconds, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil || !validVideoPolicyDuration(seconds) {
		return 0, fmt.Errorf("无法确定媒体时长")
	}
	return seconds, nil
}

func openVideoPolicyMedia(ctx context.Context, role, value string, maxBytes int64) (io.ReadCloser, error) {
	if strings.HasPrefix(value, "data:") {
		header, payload, _ := strings.Cut(strings.TrimPrefix(value, "data:"), ",")
		mime, base64Encoded := strings.CutSuffix(header, ";base64")
		if !base64Encoded || payload == "" || !strings.HasPrefix(mime, strings.TrimSuffix(role, "s")+"/") && mime != "application/octet-stream" {
			return nil, fmt.Errorf("上传文件的素材类型或编码不符")
		}
		return io.NopCloser(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))), nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("素材必须使用上传文件或可读取的 HTTP、HTTPS 直链")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, value, nil)
	if err != nil {
		return nil, fmt.Errorf("素材地址无效")
	}
	client := *SafeProxyHTTPClient()
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.User != nil {
			return fmt.Errorf("素材重定向地址无效")
		}
		req.Header.Del("Referer")
		if checkRedirect != nil {
			return checkRedirect(req, via)
		}
		if len(via) >= 5 {
			return fmt.Errorf("素材重定向次数过多")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("素材无法读取或下载超时")
	}
	if response.StatusCode != http.StatusOK || response.ContentLength > maxBytes || strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/html") {
		response.Body.Close()
		return nil, fmt.Errorf("素材无法读取或超过 %d 字节", maxBytes)
	}
	return response.Body, nil
}
