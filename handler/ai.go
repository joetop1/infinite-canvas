package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/service"
)

const userModelChannelHeader = "X-User-Model-Channel-ID"

func selectAIRequestChannel(user model.AuthUser, modelName string, channelID string, userChannelID string, publicOnly bool) (model.ModelChannel, string, error) {
	userChannelID = strings.TrimSpace(userChannelID)
	if userChannelID != "" {
		channel, err := service.SelectUserLocalModelChannelForModel(user.ID, modelName, userChannelID)
		return channel, userChannelID, err
	}
	if !service.UserCanUseRemoteModelChannel(user) {
		return model.ModelChannel{}, "", fmt.Errorf("当前账号未开放云端渠道")
	}
	channel, err := service.SelectModelChannelForModel(modelName, channelID, publicOnly)
	return channel, "", err
}

func failAIChannelSelect(w http.ResponseWriter, err error, fallback string) {
	message := strings.TrimSpace(err.Error())
	switch message {
	case "当前账号未开放云端渠道", "请先登录", "缺少模型名称", "缺少模型渠道", "本地渠道不存在", "本地渠道配置不完整", "本地渠道不支持该模型", "指定模型渠道不可用", "模型未开放":
		Fail(w, message)
	default:
		Fail(w, fallback)
	}
}

func AIImagesGenerations(w http.ResponseWriter, r *http.Request) {
	proxyAIRequest(w, r, "/images/generations")
}

func AIImagesEdits(w http.ResponseWriter, r *http.Request) {
	proxyAIRequest(w, r, "/images/edits")
}

func AIChatCompletions(w http.ResponseWriter, r *http.Request) {
	proxyAIRequest(w, r, "/chat/completions")
}

func AIResponses(w http.ResponseWriter, r *http.Request) {
	proxyAIRequest(w, r, "/responses")
}

func AIVideos(w http.ResponseWriter, r *http.Request) {
	proxyAIVideoTaskRequest(w, r)
}

func AIVideo(w http.ResponseWriter, r *http.Request, id string) {
	if serveAIVideoTask(w, r, id) {
		return
	}
	if isClientVideoTaskID(id) {
		OK(w, map[string]any{"id": id, "task_id": id, "object": "video", "status": "queued", "progress": 0})
		return
	}
	proxyAIGetRequest(w, r, "/videos/"+id)
}

func AIVideoContent(w http.ResponseWriter, r *http.Request, id string) {
	for _, adapter := range builtinAIProtocols {
		if adapter.videoContent != nil && adapter.videoContent(w, r, id) {
			return
		}
	}
	proxyAIGetRequest(w, r, "/videos/"+id+"/content")
}

func AIAudioSpeech(w http.ResponseWriter, r *http.Request) {
	proxyAIRequest(w, r, "/audio/speech")
}

func AITTSVoices(w http.ResponseWriter, r *http.Request) {
	modelName := strings.TrimSpace(r.URL.Query().Get("model"))
	if modelName == "" {
		Fail(w, "缺少模型名称")
		return
	}
	path := "/tts/voices?model=" + url.QueryEscape(modelName)
	if kind := strings.TrimSpace(r.URL.Query().Get("kind")); kind != "" {
		path += "&kind=" + url.QueryEscape(kind)
	}
	proxyAIGetRequest(w, r, path)
}

func proxyAIGetRequest(w http.ResponseWriter, r *http.Request, path string) {
	startedAt := time.Now()
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	modelName := r.URL.Query().Get("model")
	if strings.TrimSpace(modelName) == "" {
		modelName = "Agnes-Video-V2.0"
	}
	channel, _, err := selectAIRequestChannel(user, modelName, r.Header.Get("X-Model-Channel-ID"), r.Header.Get(userModelChannelHeader), false)
	if err != nil {
		log.Printf("AI proxy select channel failed: model=%s err=%v", modelName, err)
		failAIChannelSelect(w, err, "AI 接口请求失败")
		return
	}
	upstreamPath := resolveAIProxyPath(channel, modelName, path)
	method := http.MethodGet
	var request *http.Request
	if service.IsMiniMaxChannel(channel) && service.IsMiniMaxTTSModelName(modelName) && strings.HasPrefix(path, "/tts/voices") {
		method = http.MethodPost
		upstreamPath = "/v1/get_voice"
		request, err = http.NewRequest(method, resolveAIProxyURL(channel, modelName, upstreamPath), strings.NewReader(`{"voice_type":"system"}`))
	} else {
		request, err = http.NewRequest(method, resolveAIProxyURL(channel, modelName, upstreamPath), nil)
	}
	if err != nil {
		Fail(w, "AI 接口请求失败")
		return
	}
	service.SetModelChannelAuthHeader(request, channel)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	copyAIResponse(w, request, channel, aiLogContext{StartedAt: startedAt, Endpoint: path, Method: method, Model: modelName, Channel: channel, UserID: user.ID, UserDisplayName: firstNonEmpty(user.DisplayName, user.Username), RequestBody: summarizeQueryParams(r.URL.Query())}, nil)
}

func proxyAIRequest(w http.ResponseWriter, r *http.Request, path string) {
	startedAt := time.Now()
	body, contentType, modelName, err := readAIRequest(r)
	if err != nil {
		log.Printf("AI proxy request read failed: %v", err)
		Fail(w, "AI 接口请求失败")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	videoAnalysisID := r.Header.Get("X-Canvas-Video-Analysis-ID")
	redactVideoFrames := path == "/chat/completions" && videoAnalysisID != ""
	if redactVideoFrames && !service.CanUseCanvasVideoAnalysis(videoAnalysisID, user.ID) {
		Fail(w, "视频分析已结束或不存在")
		return
	}
	channel, userChannelID, err := selectAIRequestChannel(user, modelName, r.Header.Get("X-Model-Channel-ID"), r.Header.Get(userModelChannelHeader), true)
	if err != nil {
		log.Printf("AI proxy select channel failed: model=%s err=%v", modelName, err)
		failAIChannelSelect(w, err, "AI 接口请求失败")
		return
	}
	if service.IsSeedAudioVideoTranslation(parseDirectModelSpec(modelName).ModelPath) {
		Fail(w, "请通过视频任务接口使用 Seed Audio 视频翻译")
		return
	}
	nanoEdit := service.IsFalNanoBanana21Edit(channel, modelName)
	if nanoEdit && (path != "/images/edits" || strings.TrimSpace(channel.ParameterTranslation) != "") {
		Fail(w, "请通过已适配的 Fal 图片编辑接口使用 Nano Banana 2.1 Edit，并添加参考图片")
		return
	}
	credits := 0.0
	var billing service.RequestBilling
	var imageQuote service.ImageBillingQuote
	actualFalImage := false
	imagePolicyBilling := false
	if userChannelID == "" {
		billing, err = service.LoadRequestBilling(modelName)
		if err != nil {
			log.Printf("AI proxy read model cost failed: model=%s err=%v", modelName, err)
			if _, safe := err.(interface{ SafeMessage() string }); safe {
				FailError(w, err)
			} else {
				Fail(w, "AI 接口请求失败")
			}
			return
		}
		if err := billing.Validate(); err != nil {
			FailError(w, err)
			return
		}
		if err := billing.ValidateImageUpscaleBilling(channel); err != nil {
			Fail(w, err.Error())
			return
		}
		_, imageUpscale := channel.ImageUpscalePolicies[modelName]
		if imageUpscale && path != "/images/edits" {
			Fail(w, "请使用图片编辑入口提交待放大的图片")
			return
		}
		imagePolicyBilling = service.IsImagePolicyBillingRule(billing.Rule) || imageUpscale && billing.Rule == model.BillingRulePerImage
		actualFalImage = billing.Rule == model.BillingRuleFalActualImage
		switch {
		case billing.Rule == "":
			if !nanoEdit {
				credits = billing.Rate("") * float64(readAIRequestCount(body, contentType, false))
			}
		case billing.Rule == model.BillingRulePerRequest:
			credits = billing.Rate("")
		case actualFalImage:
			if !isDirectImageEndpoint(path) || strings.TrimSpace(channel.ParameterTranslation) != "" {
				Fail(w, "图片实际账单需要使用已适配的 Fal 图片接口")
				return
			}
		case billing.Rule == model.BillingRulePerImage || imagePolicyBilling:
			if !strings.HasPrefix(path, "/images/") || strings.TrimSpace(channel.ParameterTranslation) != "" {
				Fail(w, "按张计费需要可核对出图数量的图片接口")
				return
			}
		default:
			Fail(w, "该模型的计费规则仅适用于视频接口")
			return
		}
	}
	if channel.StrictContracts && strings.TrimSpace(channel.ParameterTranslation) != "" {
		Fail(w, "统一模型适配不能与自定义参数转译混用，请使用独立渠道")
		return
	}
	if serveParameterTranslation(w, r, body, path, channel, user, credits, startedAt) {
		return
	}
	upstreamPath := resolveAIProxyPath(channel, modelName, path)
	prepared, _, err := prepareAIProtocolRequest(aiProtocolRequest{
		mode: aiProtocolProxyRequest, body: body, contentType: contentType, modelName: modelName,
		channel: channel, endpoint: path, path: upstreamPath,
	})
	if err != nil {
		log.Printf("AI proxy normalize %s request failed: model=%s err=%v", prepared.failureLabel, modelName, err)
		message := "AI 接口请求失败"
		if prepared.failureLabel == "MiMo TTS" || prepared.failureLabel == "MiniMax TTS" || prepared.failureLabel == "AutoDL" || prepared.failureLabel == "Fal" || prepared.failureLabel == "Replicate" {
			message = err.Error()
		}
		Fail(w, message)
		return
	}
	ctx := context.Background()
	if actualFalImage || r.Header.Get("X-Canvas-Node-Request") == "true" {
		ctx = r.Context()
	}
	if ctx.Err() != nil {
		return
	}
	body, contentType, upstreamPath = prepared.body, prepared.contentType, prepared.path
	if billing.Rule == model.BillingRulePerImage || imagePolicyBilling {
		payload, err := preparedImageBillingPayload(prepared)
		if err != nil {
			Fail(w, err.Error())
			return
		}
		if imagePolicyBilling {
			imageQuote, err = billing.ImagePolicyQuote(channel, payload)
			if err == nil {
				body, err = json.Marshal(payload)
				credits = imageQuote.Reserve
			}
		} else {
			credits, err = billing.ImageCredits(channel, payload)
		}
		if err != nil {
			Fail(w, err.Error())
			return
		}
	} else if nanoEdit && userChannelID == "" && billing.Rule == "" {
		credits, err = nanoBanana21EditCredits(billing, body)
		if err != nil {
			Fail(w, err.Error())
			return
		}
	}
	if strings.HasPrefix(path, "/images/") {
		if err := service.CheckMediaContractAccess(ctx, channel, modelName, body); err != nil {
			Fail(w, err.Error())
			return
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, service.BuildModelChannelURL(channel, upstreamPath), bytes.NewReader(body))
	if err != nil {
		log.Printf("AI proxy build request failed: url=%s err=%v", service.BuildModelChannelURL(channel, upstreamPath), err)
		Fail(w, "AI 接口请求失败")
		return
	}
	service.SetModelChannelAuthHeader(request, channel)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if service.IsUCloudChannel(channel) && (path == "/images/generations" || path == "/images/edits") {
		if err := service.PrepareUCloudImageRequest(request, channel); err != nil {
			log.Printf("AI proxy prepare UCloud image failed: model=%s err=%v", modelName, err)
			Fail(w, err.Error())
			return
		}
	}
	if service.IsUCloudChannel(channel) && path == "/audio/speech" {
		if err := service.PrepareUCloudAudioRequest(request, channel); err != nil {
			log.Printf("AI proxy prepare UCloud audio failed: model=%s err=%v", modelName, err)
			Fail(w, err.Error())
			return
		}
	}
	if imageQuote.Reserve > 0 || actualFalImage {
		if ctx.Err() != nil {
			return
		}
		// Once reserved, finish submitting and recording the provider request
		// even if the browser disconnects or the canvas task is cancelled.
		request = request.WithContext(context.WithoutCancel(ctx))
	}
	var falImageJobID string
	if actualFalImage {
		payload, err := preparedImageBillingPayload(prepared)
		if err != nil {
			Fail(w, err.Error())
			return
		}
		quote, err := billing.FalImageBillingQuote(ctx, channel, payload)
		if err != nil {
			FailError(w, err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		taskID, _ := ctx.Value(canvasImageBillingTaskKey{}).(string)
		falImageJobID, err = service.ReserveFalImageBilling(quote, user.ID, taskID, channel, modelName)
		if err != nil {
			log.Printf("Fal image billing reserve failed: model=%s err=%v", modelName, err)
			FailError(w, err)
			return
		}
		credits = quote.Reserve
	} else if credits > 0 {
		if err := service.ConsumeUserCredits(user.ID, modelName, credits, upstreamPath); err != nil {
			FailError(w, err)
			return
		}
	}
	logContext := aiLogContext{
		StartedAt:            startedAt,
		Endpoint:             path,
		Method:               http.MethodPost,
		Model:                modelName,
		Channel:              channel,
		UserID:               user.ID,
		UserDisplayName:      firstNonEmpty(user.DisplayName, user.Username),
		Credits:              credits,
		RequestBody:          summarizeAIRequest(body, contentType, redactVideoFrames),
		falImageBillingJobID: falImageJobID,
	}
	if imageQuote.Reserve > 0 {
		logContext.settleImageCount = func(outputCount int) (float64, error) {
			final, err := imageQuote.FinalCredits(outputCount)
			if err != nil {
				return 0, err
			}
			if err := service.RefundImageBillingDifference(user.ID, modelName, imageQuote.Reserve-final, upstreamPath); err != nil {
				log.Printf("AI image settlement failed: user=%s model=%s err=%v", user.ID, modelName, err)
				return 0, fmt.Errorf("图片费用结算失败，请联系管理员")
			}
			return final, nil
		}
	}
	copyAIResponse(w, request, channel, logContext, func() {
		if !actualFalImage && credits > 0 && (imageQuote.Reserve > 0 || ctx.Err() == nil) {
			refund := service.RefundUserCredits
			if imageQuote.Reserve > 0 {
				refund = service.RefundImageBillingDifference
			}
			if err := refund(user.ID, modelName, credits, upstreamPath); err != nil {
				log.Printf("AI proxy refund credits failed: user=%s model=%s credits=%g err=%v", user.ID, modelName, credits, err)
			}
		}
	})
}

func geminiStreamRequested(body []byte) bool {
	var payload struct {
		Stream *bool `json:"stream"`
	}
	return json.Unmarshal(body, &payload) == nil && payload.Stream != nil && *payload.Stream
}

type aiLogContext struct {
	StartedAt            time.Time
	Endpoint             string
	Method               string
	Model                string
	Channel              model.ModelChannel
	UserID               string
	UserDisplayName      string
	Credits              float64
	RequestBody          string
	OutcomeKnown         bool
	settleImageCount     func(int) (float64, error)
	falImageBillingJobID string
}

func copyAIResponse(w http.ResponseWriter, request *http.Request, channel model.ModelChannel, logContext aiLogContext, onFailure func()) {
	client := service.HTTPClientForChannel(channel)
	if logContext.falImageBillingJobID != "" {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	response, err := client.Do(request)
	if err != nil {
		log.Printf("AI proxy request failed: url=%s err=%v", request.URL.String(), err)
		if onFailure != nil {
			onFailure()
		}
		saveAIProxyLog(logContext, 0, "", err.Error())
		Fail(w, "AI 接口请求失败")
		return
	}
	defer response.Body.Close()

	if response.StatusCode >= http.StatusBadRequest || logContext.falImageBillingJobID != "" && response.StatusCode >= http.StatusMultipleChoices {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 256*1024))
		recordFalImageBillingResponse(logContext.falImageBillingJobID, response, payload)
		log.Printf("AI upstream error: url=%s status=%d body=%s", request.URL.String(), response.StatusCode, strings.TrimSpace(string(payload)))
		if onFailure != nil {
			onFailure()
		}
		saveAIProxyLog(logContext, response.StatusCode, string(payload), strings.TrimSpace(string(payload)))
		message := readUpstreamAIErrorMessage(payload, response.StatusCode)
		if service.IsTokenDanceChannel(channel) {
			message = firstNonEmpty(service.TokenDanceRecoveryMessage(response.Header.Get("TokenDance-Recovery-Action")), message)
		}
		Fail(w, message)
		return
	}

	if copyAIProtocolResponse(w, response, request, channel, logContext, onFailure) {
		return
	}

	for key, values := range response.Header {
		if strings.EqualFold(key, "Content-Length") {
			continue
		}
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	responseBody := copyAIResponseBody(w, response.Body, !strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "video/"))
	saveAIProxyLog(logContext, response.StatusCode, responseBody, "")
}

func copyAIResponseBody(w http.ResponseWriter, body io.Reader, capture bool) string {
	flusher, canFlush := w.(http.Flusher)
	buffer := make([]byte, 32*1024)
	var logBuffer strings.Builder
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return logBuffer.String()
			}
			if capture && logBuffer.Len() < 64*1024 {
				_, _ = logBuffer.Write(buffer[:min(n, 64*1024-logBuffer.Len())])
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if err != nil {
			return logBuffer.String()
		}
	}
}

func saveAIProxyLog(context aiLogContext, status int, responseBody string, errorMessage string) {
	if context.StartedAt.IsZero() {
		context.StartedAt = time.Now()
	}
	if service.IsGeminiChannel(context.Channel) {
		if context.Endpoint == "/images/generations" || context.Endpoint == "/images/edits" || context.Endpoint == "/audio/speech" {
			responseBody = "[redacted Gemini media response]"
		} else if strings.TrimSpace(responseBody) != "" {
			responseBody = summarizeAIRequest([]byte(responseBody), "application/json")
		}
	}
	service.SaveAICallLog(service.AICallLogInput{
		UserID:          context.UserID,
		UserDisplayName: context.UserDisplayName,
		Endpoint:        context.Endpoint,
		Method:          context.Method,
		Model:           context.Model,
		ChannelID:       context.Channel.ID,
		ChannelName:     context.Channel.Name,
		Status:          status,
		DurationMs:      time.Since(context.StartedAt).Milliseconds(),
		Credits:         context.Credits,
		RequestBody:     context.RequestBody,
		ResponseBody:    responseBody,
		Error:           errorMessage,
		OutcomeKnown:    context.OutcomeKnown,
	})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func summarizeAIRequest(body []byte, contentType string, redactVideoFrames ...bool) string {
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return summarizeMultipartAIRequest(body, contentType)
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err == nil {
		redactLargeImages(&payload, len(redactVideoFrames) > 0 && redactVideoFrames[0])
		if encoded, err := json.MarshalIndent(payload, "", "  "); err == nil {
			return string(encoded)
		}
	}
	return string(body)
}

func summarizeQueryParams(values map[string][]string) string {
	if len(values) == 0 {
		return ""
	}
	encoded, _ := json.MarshalIndent(values, "", "  ")
	return string(encoded)
}

func summarizeMultipartAIRequest(body []byte, contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "multipart/form-data"
	}
	form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(32 << 20)
	if err != nil {
		return "multipart/form-data"
	}
	defer form.RemoveAll()
	summary := map[string]any{"fields": form.Value}
	files := []map[string]any{}
	for field, headers := range form.File {
		for _, header := range headers {
			files = append(files, map[string]any{"field": field, "filename": header.Filename, "size": header.Size, "contentType": header.Header.Get("Content-Type")})
		}
	}
	summary["files"] = files
	encoded, _ := json.MarshalIndent(summary, "", "  ")
	return string(encoded)
}

func readUpstreamAIErrorMessage(body []byte, statusCode int) string {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg     string          `json:"msg"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			return payload.Error.Message
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return payload.Msg
		}
		if strings.TrimSpace(payload.Message) != "" {
			return payload.Message
		}
		// [CUSTOM] Fal.ai / Replicate 沿用 FastAPI 的报错体 `{"detail": ...}`，
		// 既不叫 error.message 也不叫 msg，不认它就只剩"AI 接口请求失败：400"。
		if message := readUpstreamDetailMessage(payload.Detail); message != "" {
			return message
		}
	}
	var textError struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &textError) == nil && strings.TrimSpace(textError.Error) != "" {
		return textError.Error
	}
	// 非 JSON 的纯文本错误（网关、反向代理）比状态码更有信息量；
	// HTML 页面与二进制噪声仍然只回状态码。
	if message := readUpstreamPlainTextError(body); message != "" {
		return message
	}
	if statusCode > 0 {
		return fmt.Sprintf("AI 接口请求失败：%d", statusCode)
	}
	return "AI 接口请求失败"
}

func redactLargeImages(value *any, redactVideoFrames bool) {
	switch typed := (*value).(type) {
	case map[string]any:
		if redactVideoFrames {
			if inline, ok := typed["inlineData"].(map[string]any); ok {
				mimeType, _ := inline["mimeType"].(string)
				if data, ok := inline["data"].(string); ok && strings.HasPrefix(mimeType, "image/") {
					inline["data"] = fmt.Sprintf("[redacted media/string len=%d]", len(data))
				}
			}
		}
		for key, item := range typed {
			redactLargeImages(&item, redactVideoFrames)
			typed[key] = item
		}
	case []any:
		for index, item := range typed {
			redactLargeImages(&item, redactVideoFrames)
			typed[index] = item
		}
	case string:
		if strings.HasPrefix(typed, "data:image/") || strings.HasPrefix(typed, "data:video/") || strings.HasPrefix(typed, "data:audio/") || len(typed) > 2048 && looksLikeBase64(typed) {
			*value = fmt.Sprintf("[redacted media/string len=%d]", len(typed))
		}
	}
}

func looksLikeBase64(value string) bool {
	for _, char := range value[:min(len(value), 200)] {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '+' || char == '/' || char == '=') {
			return false
		}
	}
	return true
}

func readAIRequest(r *http.Request) ([]byte, string, string, error) {
	contentType := r.Header.Get("Content-Type")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, "", "", err
	}
	modelName := ""
	if strings.HasPrefix(contentType, "multipart/form-data") {
		modelName = readMultipartModel(body, contentType)
	} else {
		var payload struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &payload)
		modelName = payload.Model
	}
	if strings.TrimSpace(modelName) == "" {
		return nil, "", "", errMissingModel
	}
	return body, contentType, modelName, nil
}

func readMultipartModel(body []byte, contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	form, err := reader.ReadForm(32 << 20)
	if err != nil {
		return ""
	}
	defer form.RemoveAll()
	if values := form.Value["model"]; len(values) > 0 {
		return values[0]
	}
	return ""
}

func readAIRequestCount(body []byte, contentType string, video bool) int {
	count := 1
	var videoPayload map[string]any
	if strings.HasPrefix(contentType, "multipart/form-data") {
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			return count
		}
		form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(32 << 20)
		if err != nil {
			return count
		}
		defer form.RemoveAll()
		if video {
			count = 0
			for _, field := range []string{"seconds", "duration"} {
				if values := form.Value[field]; len(values) > 0 {
					if _, err := fmt.Sscan(values[0], &count); err == nil && count != 0 {
						break
					}
				}
			}
		} else if values := form.Value["n"]; len(values) > 0 {
			_, _ = fmt.Sscan(values[0], &count)
		}
	} else if video {
		count = 0
		if json.Unmarshal(body, &videoPayload) == nil {
			for _, field := range []string{"seconds", "duration", "parameters.durationSeconds"} {
				if _, err := fmt.Sscan(readStringPath(videoPayload, field), &count); err == nil && count != 0 {
					break
				}
			}
		}
	} else {
		var payload struct {
			N int `json:"n"`
		}
		_ = json.Unmarshal(body, &payload)
		count = payload.N
	}
	if video && count == -1 {
		return 15
	}
	if video && count < 1 {
		frames := readIntPath(videoPayload, "num_frames")
		frameRate := readIntPath(videoPayload, "frame_rate")
		if frames > 1 && frameRate > 0 {
			count = (frames - 1 + frameRate - 1) / frameRate
		}
	}
	if count < 1 {
		return 1
	}
	return count
}

func readAIRequestResolution(body []byte, contentType string) string {
	if strings.HasPrefix(contentType, "multipart/form-data") {
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			return ""
		}
		form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(32 << 20)
		if err != nil {
			return ""
		}
		defer form.RemoveAll()
		for _, field := range []string{"resolution_name", "resolution"} {
			if values := form.Value[field]; len(values) > 0 {
				return values[0]
			}
		}
		return ""
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	return firstNonEmpty(
		readStringPath(payload, "resolution_name"),
		readStringPath(payload, "resolution"),
		readStringPath(payload, "parameters.resolution"),
		readStringPath(payload, "_parameterTranslation.variables.resolution"),
	)
}

func resolveAIProxyURL(channel model.ModelChannel, modelName string, path string) string {
	for _, adapter := range builtinAIProtocols {
		if adapter.url != nil {
			if resolved, ok := adapter.url(channel, modelName, path); ok {
				return resolved
			}
		}
	}
	return service.BuildModelChannelURL(channel, path)
}

func agnesVideoQueryID(modelName string, path string) (string, bool) {
	if !isAgnesVideoModel(modelName) || !strings.HasPrefix(path, "/videos/") || strings.HasSuffix(path, "/content") {
		return "", false
	}
	id := strings.TrimPrefix(path, "/videos/")
	if strings.HasPrefix(id, "video_") {
		return id, true
	}
	return "", false
}

func resolveAIProxyPath(channel model.ModelChannel, modelName string, path string) string {
	for _, adapter := range builtinAIProtocols {
		if adapter.path != nil {
			if resolved, ok := adapter.path(channel, modelName, path); ok {
				return resolved
			}
		}
	}
	return path
}

func isCogVideoX3Model(modelName string) bool {
	return strings.EqualFold(strings.TrimSpace(modelName), "cogvideox-3")
}

func isAgnesVideoModel(modelName string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(modelName)), "agnes-video")
}

var errMissingModel = &aiError{"缺少模型名称"}

type aiError struct {
	message string
}

func (err *aiError) Error() string {
	return err.message
}
