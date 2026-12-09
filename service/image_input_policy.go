package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/tigerowo/infinite-canvas/model"
)

const (
	maxImageEditReferences = 14
	maxVideoToImageBytes   = 15_000_000
)

func IsImageInputContractMode(mode string) bool {
	switch mode {
	case model.MediaContractModeImageEdit, model.MediaContractModeDensePerception, model.MediaContractModeVideoToImage:
		return true
	}
	return false
}

func validateImageInputPolicy(channel model.ModelChannel, name string, policy model.ImageInputPolicy) error {
	if !channel.StrictContracts || !officialFalBillingChannel(channel) || strings.TrimSpace(channel.ParameterTranslation) != "" {
		return fmt.Errorf("此模板需要启用统一模型适配的 Fal 官方渠道")
	}
	if !fullModelPolicyEndpoint.MatchString(name) || IsFalNanoBanana21Edit(channel, name) {
		return fmt.Errorf("请选择可配置的完整图片模型端点")
	}
	if _, ok := channel.ImageUpscalePolicies[name]; ok {
		return fmt.Errorf("同一端点只能使用一个图片输入模板")
	}
	if _, ok := channel.VideoPolicies[name]; ok {
		return fmt.Errorf("同一端点不能同时配置图片输入和视频生成规则")
	}
	switch policy.Mode {
	case model.MediaContractModeImageEdit:
		if policy.MaxInputImages < 1 || policy.MaxInputImages > maxImageEditReferences {
			return fmt.Errorf("最多参考图需为 1 至 %d 张", maxImageEditReferences)
		}
	case model.MediaContractModeDensePerception:
		if policy.MaxInputImages != 1 {
			return fmt.Errorf("图像感知需使用一张原图")
		}
		if !validImageInputChoices(policy.Tasks, policy.DefaultTask) {
			return fmt.Errorf("请选择图像感知任务和默认任务")
		}
	case model.MediaContractModeVideoToImage:
		if policy.MaxInputImages != 0 || policy.MaxVideoBytes < 1 || policy.MaxVideoBytes > maxVideoToImageBytes {
			return fmt.Errorf("视频生图需使用一段不超过 15 MB 的原视频")
		}
	default:
		return fmt.Errorf("请选择支持的图片输入模板")
	}
	if policy.Mode != model.MediaContractModeDensePerception && (len(policy.Tasks) != 0 || policy.DefaultTask != "") ||
		policy.Mode != model.MediaContractModeVideoToImage && policy.MaxVideoBytes != 0 {
		return fmt.Errorf("请清除与所选图片模板无关的设置")
	}
	if !validImageInputChoices(policy.Resolutions, policy.DefaultResolution) {
		return fmt.Errorf("请选择输出档位和默认档位")
	}
	return nil
}

func validImageInputChoices(values []string, defaultValue string) bool {
	seen := map[string]bool{}
	for _, value := range values {
		key := strings.ToLower(strings.TrimSpace(value))
		if key == "" || seen[key] {
			return false
		}
		seen[key] = true
	}
	return seen[strings.ToLower(strings.TrimSpace(defaultValue))]
}

func validateImageInputPolicies(channels, saved []model.ModelChannel) error {
	previous := make(map[string]model.ModelChannel, len(saved))
	for _, channel := range saved {
		previous[channel.ID] = channel
	}
	for _, channel := range channels {
		for name, policy := range channel.ImageInputPolicies {
			fail := func(reason string) error {
				return safeMessageError{message: fmt.Sprintf("模型 %s 的图片输入配置：%s", name, reason)}
			}
			if !slices.Contains(channel.Models, name) {
				return fail("模型不在该渠道中")
			}
			if err := validateImageInputPolicy(channel, name, policy); err != nil {
				return fail(err.Error())
			}
			old := previous[channel.ID]
			if !channel.Enabled || old.Enabled && mediaContractKey(old, name) == mediaContractKey(channel, name) {
				continue
			}
			entry := cachedMediaContract(channel, name)
			if entry == nil || entry.Description.Status != "ready" || entry.Description.Mode != policy.Mode {
				return fail("请先同步并验证官方图片输入规范")
			}
		}
	}
	return nil
}

func verifiedImageContractOutput(document map[string]any, path, mode string) bool {
	if mode == model.MediaContractModeDensePerception {
		return verifiedFalContractOutput(document, path, "image", "object")
	}
	return verifiedFalContractOutput(document, path, "images", "array")
}

func verifiedFalContractOutput(document map[string]any, path, field, kind string) bool {
	resultPath := "/" + path + "/requests/{request_id}"
	ref, _ := contractMapPath(document, "paths", resultPath, "get", "responses", "200", "content", "application/json", "schema", "$ref").(string)
	if !strings.HasPrefix(ref, "#/components/schemas/") {
		return false
	}
	root := map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$ref": ref, "components": document["components"]}
	normalizeContractNullable(root)
	data, err := json.Marshal(root)
	if err != nil {
		return false
	}
	const resource = "https://canvas.invalid/media-output.json"
	compiler := jsonschema.NewCompiler()
	compiler.LoadURL = func(string) (io.ReadCloser, error) { return nil, errors.New("模型规范不允许读取外部引用") }
	if err := compiler.AddResource(resource, bytes.NewReader(data)); err != nil {
		return false
	}
	output, err := compiler.Compile(resource)
	if err != nil {
		return false
	}
	if !slices.Contains(contractRequired(output, 0), field) {
		return false
	}
	image := contractTypeSchema(contractProperties(output, 0)[field], kind, 0)
	if image == nil {
		return false
	}
	if kind == "array" {
		item := image.Items2020
		if item == nil {
			item, _ = image.Items.(*jsonschema.Schema)
		}
		image = contractTypeSchema(item, "object", 0)
	}
	return image != nil && slices.Contains(contractRequired(image, 0), "url") &&
		contractTypeSchema(contractProperties(image, 0)["url"], "string", 0) != nil
}

func applyImageInputPolicy(entry *mediaContractEntry, policy model.ImageInputPolicy) error {
	contract := &entry.Description
	prompt, images, videos := contract.Bindings["prompt"], contract.Bindings["images"], contract.Bindings["videos"]
	if contract.Capability != "image" {
		return fmt.Errorf("此模板要求官方规范返回图片")
	}
	resolution, err := imageInputEnum(contract.Bindings["resolution"], policy.Resolutions, policy.DefaultResolution)
	if err != nil || resolution.Name != "resolution" {
		return fmt.Errorf("请选择官方规范支持的图片分辨率和默认档位")
	}
	bindings := map[string]model.MediaContractField{"resolution": resolution}
	if prompt.Type == "string" {
		bindings["prompt"] = prompt
	}
	if policy.Mode != model.MediaContractModeDensePerception && (prompt.Name != "prompt" || prompt.Type != "string" || !prompt.Required) {
		return fmt.Errorf("官方规范须提供必填提示词")
	}
	switch policy.Mode {
	case model.MediaContractModeImageEdit:
		raw := contractTypeSchema(entry.Properties[images.Name], "array", 0)
		if images.Name != "image_urls" || raw == nil || policy.MaxInputImages < raw.MinItems || images.MaxItems > 0 && policy.MaxInputImages > images.MaxItems {
			return fmt.Errorf("官方规范须支持所选数量的参考图片数组")
		}
		images.Required, images.MaxItems = true, policy.MaxInputImages
		bindings["images"] = images
	case model.MediaContractModeDensePerception:
		if images.Name != "image_url" || images.Type != "string" || !images.Required || prompt.Required {
			return fmt.Errorf("官方规范须提供一张原图，并允许省略提示词")
		}
		task := contractTypeSchema(entry.Properties["task"], "string", 0)
		if task == nil || !slices.Contains(contractRequired(entry.Schema, 0), "task") {
			return fmt.Errorf("官方规范须提供图像感知任务")
		}
		field, err := imageInputEnum(contractField("task", task), policy.Tasks, policy.DefaultTask)
		if err != nil {
			return fmt.Errorf("请选择官方规范支持的感知任务")
		}
		field.Required = true
		bindings["task"], bindings["images"] = field, images
		if target := contractTypeSchema(entry.Properties["target"], "string", 0); target != nil {
			bindings["target"] = contractField("target", target)
		}
	case model.MediaContractModeVideoToImage:
		if videos.Name != "video_url" || videos.Type != "string" || !videos.Required {
			return fmt.Errorf("官方规范须提供单段必填原视频")
		}
		bindings["videos"] = videos
		contract.MediaLimits = map[string]model.VideoPolicyMediaLimits{"videos": {MaxItems: 1, MaxBytes: policy.MaxVideoBytes}}
	}
	for _, name := range []string{"aspect_ratio", "output_format"} {
		if field := effectiveContractSchema(entry.Properties[name], 0); field != nil && slices.Contains(field.Types, "string") && len(field.Enum) > 0 {
			bindings[name] = contractField(name, field)
		}
	}
	contract.Bindings, contract.Mode = bindings, policy.Mode
	contract.MaxReferences = max(1, policy.MaxInputImages)
	return nil
}

func imageInputEnum(field model.MediaContractField, allowed []string, defaultValue string) (model.MediaContractField, error) {
	if field.Type != "string" || len(field.Values) == 0 {
		return field, fmt.Errorf("官方规范没有提供可核对的枚举")
	}
	values := make([]any, 0, len(allowed))
	for _, value := range allowed {
		canonical, err := castContractValue(value, field)
		if err != nil {
			return field, err
		}
		values = append(values, canonical)
	}
	field.Values = values
	var err error
	field.Default, err = castContractValue(defaultValue, field)
	return field, err
}

func prepareConfiguredImageInput(entry *mediaContractEntry, endpoint string, body map[string]any) (map[string]any, error) {
	contract := entry.Description
	if endpoint != "/images/edits" {
		return nil, fmt.Errorf("请通过图片编辑入口添加此模板需要的素材")
	}
	// Translate only these Canvas fields. Provider flags outside the template retain their official defaults.
	for _, name := range []string{"input_reference[]", "video_reference[]", "audio_reference[]", "first_frame_url", "last_frame_url", "image_urls", "video_urls", "pdf_url", "mask", "mask_url"} {
		if contractText(body[name]) != "" {
			return nil, fmt.Errorf("当前图片模板不支持额外素材")
		}
	}
	out := map[string]any{}
	bindings := contract.Bindings
	if field := bindings["prompt"]; field.Name != "" {
		prompt := contractText(body["prompt"])
		if prompt == "" && field.Required {
			return nil, fmt.Errorf("请填写提示词")
		}
		if prompt != "" {
			out[field.Name] = prompt
		}
	}
	images := contractReferences(body["image"])
	if field := bindings["images"]; field.Name != "" {
		if len(images) == 0 || len(images) > field.MaxItems || slices.Contains(images, "") {
			return nil, fmt.Errorf("请提供 1 至 %d 张原图", field.MaxItems)
		}
		if field.Type == "array" {
			values := make([]any, len(images))
			for i, image := range images {
				values[i] = image
			}
			out[field.Name] = values
		} else {
			out[field.Name] = images[0]
		}
	} else if len(images) > 0 {
		return nil, fmt.Errorf("当前配置仅接收一段原视频")
	}
	video := contractText(body["video_url"])
	if field := bindings["videos"]; field.Name != "" {
		if err := validateImageInputVideo(video, contract.MediaLimits["videos"].MaxBytes); err != nil {
			return nil, err
		}
		out[field.Name] = video
	} else if video != "" {
		return nil, fmt.Errorf("当前配置仅接收图片素材")
	}
	for _, item := range []struct{ role, key string }{
		{"resolution", "resolution_name"},
		{"task", "image_task"},
		{"aspect_ratio", "aspect_ratio"},
		{"output_format", "output_format"},
	} {
		requested := contractText(body[item.key])
		field, ok := bindings[item.role]
		if !ok {
			if requested != "" {
				return nil, fmt.Errorf("官方模板不支持参数 %s", item.key)
			}
			continue
		}
		if requested == "" {
			requested = contractText(field.Default)
		}
		if requested != "" {
			value, err := castContractValue(requested, field)
			if err != nil {
				return nil, err
			}
			out[field.Name] = value
		}
	}
	if target := contractText(body["image_target"]); target != "" {
		field, ok := bindings["target"]
		if !ok || out["task"] != "instance_segmentation" {
			return nil, fmt.Errorf("目标类别仅用于实例分割")
		}
		out[field.Name] = target
	}
	if contractTypeSchema(entry.Properties["num_images"], "integer", 0) != nil {
		out["num_images"] = 1
	}
	if contractTypeSchema(entry.Properties["limit_generations"], "boolean", 0) != nil {
		out["limit_generations"] = true
	}
	if err := entry.Schema.Validate(out); err != nil {
		return nil, fmt.Errorf("图片参数不符合官方规范：%s", contractValidationMessage(err))
	}
	return out, nil
}

func validateImageInputVideo(value string, maxBytes int64) error {
	header, data, found := strings.Cut(value, ",")
	mediaType, encoded := strings.CutSuffix(header, ";base64")
	if !found || !encoded || !strings.HasPrefix(mediaType, "data:video/") || mediaType == "data:video/" || data == "" {
		return fmt.Errorf("请上传一段视频文件")
	}
	// Validate exactly the payload sent to Fal, without fetching a mutable URL.
	reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
	n, err := io.Copy(io.Discard, io.LimitReader(reader, maxBytes+1))
	if err != nil || n == 0 || n > maxBytes {
		return fmt.Errorf("视频无法读取或超过 %d 字节", maxBytes)
	}
	return nil
}
