package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/service"
)

func StartVideoTaskPoller() {
	service.StartVideoTaskPoller(pollVideoTaskFromUpstream)
}

func UserVideoTasks(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	tasks, err := service.ListUserVideoTasks(user.ID, "video-workbench", 100)
	if err != nil {
		log.Printf("list video tasks failed: user=%s err=%v", user.ID, err)
		Fail(w, "AI 接口请求失败")
		return
	}
	OK(w, tasks)
}

func DeleteUserVideoTask(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		Fail(w, "视频任务不存在")
		return
	}
	if err := service.DeleteUserVideoTask(user.ID, id); err != nil {
		log.Printf("delete video task failed: user=%s id=%s err=%v", user.ID, id, err)
		Fail(w, "AI 接口请求失败")
		return
	}
	OK(w, map[string]any{"deleted": true})
}

func proxyAIVideoTaskRequest(w http.ResponseWriter, r *http.Request) {
	startedAt := time.Now()
	body, contentType, modelName, err := readAIRequest(r)
	if err != nil {
		log.Printf("AI video request read failed: %v", err)
		Fail(w, "AI 接口请求失败")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	taskContext := context.Background()
	if id := readClientVideoTaskID(r); id != "" {
		var cleanup func()
		taskContext, cleanup, err = service.CanvasTaskContext("video", user.ID, id)
		if err != nil {
			FailError(w, err)
			return
		}
		defer cleanup()
		requestContext, cancel := context.WithCancel(r.Context())
		stopCancel := context.AfterFunc(taskContext, cancel)
		defer stopCancel()
		defer cancel()
		r = r.WithContext(requestContext)
	}
	channel, userChannelID, err := selectAIRequestChannel(user, modelName, r.Header.Get("X-Model-Channel-ID"), r.Header.Get(userModelChannelHeader), true)
	if err != nil {
		log.Printf("AI video select channel failed: model=%s err=%v", modelName, err)
		failAIChannelSelect(w, err, "AI 接口请求失败")
		return
	}
	modelPath := parseDirectModelSpec(modelName).ModelPath
	seedTranslation := service.IsSeedAudioVideoTranslation(modelPath)
	policy := channel.VideoPolicies[modelPath]
	motionTransfer := policy.Mode == model.VideoPolicyModeMotionTransfer
	splitVideo := service.IsSplitVideoPolicyMode(policy.Mode)
	if motionTransfer && modelPath != modelName {
		Fail(w, "动作迁移请使用完整模型端点，移除模型参数覆写")
		return
	}
	if splitVideo && modelPath != modelName {
		Fail(w, "请使用完整视频模型端点，移除模型参数覆写")
		return
	}
	if seedTranslation && (!service.IsSeedAudioVideoTranslation(modelName) || !service.IsFalChannel(channel) || strings.TrimSpace(channel.ParameterTranslation) != "") {
		Fail(w, "请使用已适配的 Fal 官方视频翻译端点，移除模型参数覆写和自定义参数转译")
		return
	}
	credits := 0.0
	if service.IsFalChannel(channel) && service.GeminiFamilyContractMode(modelName) != "" && strings.TrimSpace(channel.ParameterTranslation) != "" {
		Fail(w, "此 Gemini 端点不支持自定义参数转译，请使用已适配的 Fal 素材输入")
		return
	}
	var billingQuote service.VideoBillingQuote
	billingResolution, billingSeconds := readAIRequestResolution(body, contentType), readAIRequestCount(body, contentType, true)
	if userChannelID == "" && strings.TrimSpace(channel.ParameterTranslation) != "" {
		credits, err = service.VideoModelCost(channel, modelName, billingResolution, billingSeconds, nil)
		if err != nil {
			log.Printf("AI video read model cost failed: model=%s err=%v", modelName, err)
			FailError(w, err)
			return
		}
	}
	if channel.StrictContracts && strings.TrimSpace(channel.ParameterTranslation) != "" {
		Fail(w, "统一模型适配不能与自定义参数转译混用，请使用独立渠道")
		return
	}
	if serveParameterTranslationVideo(w, r, body, channel, userChannelID, user, credits, startedAt) {
		return
	}
	upstreamPath := resolveAIProxyPath(channel, modelName, "/videos")
	if service.IsTokenDanceChannel(channel) {
		prepared, _, prepareErr := prepareAIProtocolRequest(aiProtocolRequest{
			mode: aiProtocolVideoRequest, body: body, contentType: contentType, modelName: modelName,
			channel: channel, endpoint: "/videos", path: upstreamPath,
		})
		body, contentType, upstreamPath, err = prepared.body, prepared.contentType, prepared.path, prepareErr
	} else {
		body, contentType, err = normalizeVideoCreateBody(body, contentType, modelName, channel, upstreamPath)
	}
	if err != nil {
		log.Printf("AI video normalize request failed: model=%s err=%v", modelName, err)
		// [CUSTOM] Fal / Replicate 的转译错误包含可操作的参数校验信息。
		if service.IsAutoDLChannel(channel) || service.IsFalChannel(channel) || service.IsReplicateChannel(channel) {
			Fail(w, err.Error())
			return
		}
		Fail(w, "AI 接口请求失败")
		return
	}
	requestURL := service.BuildModelChannelURL(channel, upstreamPath)
	if userChannelID == "" && !seedTranslation && !motionTransfer && !splitVideo {
		billingQuote, err = service.PrepareVideoBilling(r.Context(), channel, modelName, billingResolution, billingSeconds, body)
		if err != nil {
			FailError(w, err)
			return
		}
		credits = billingQuote.Credits
	}
	logContext := aiLogContext{
		StartedAt: startedAt, Endpoint: "/videos", Method: http.MethodPost, Model: modelName,
		Channel: channel, UserID: user.ID, UserDisplayName: firstNonEmpty(user.DisplayName, user.Username),
		Credits: credits, RequestBody: summarizeAIRequest(body, contentType),
	}
	fingerprintInput := append([]byte(modelName+"\x00"+channel.ID+"\x00"+userChannelID+"\x00"+readVideoTaskSource(r)+"\x00"+readVideoTaskSourceID(r)+"\x00"), body...)
	fingerprint := sha256.Sum256(fingerprintInput)
	clientTaskID := readClientVideoTaskID(r)
	if clientTaskID == "" {
		clientTaskID = "client_video_task_" + uuid.NewString()
	}
	seconds, size := readVideoRequestOptions(body, contentType)
	var source *service.SeedAudioTranslationSource
	var motion *service.MotionVideoSource
	var splitMedia *service.SplitVideoPolicyMedia
	var preflight func(context.Context) (service.VideoGenerationPreflight, error)
	if seedTranslation {
		defer func() {
			if source != nil {
				source.Close()
			}
		}()
		preflight = func(ctx context.Context) (prepared service.VideoGenerationPreflight, err error) {
			source, err = service.PrepareSeedAudioTranslationSource(ctx, channel, body)
			if err != nil {
				return prepared, err
			}
			prepared.Seconds = strconv.FormatFloat(source.Seconds, 'f', -1, 64)
			if userChannelID == "" {
				prepared.VideoBillingQuote, err = service.PrepareSourceVideoBilling(ctx, channel, modelName, source.Seconds)
				logContext.Credits = prepared.Credits
			}
			return prepared, err
		}
	} else if motionTransfer {
		defer func() {
			if motion != nil {
				motion.Close()
			}
		}()
		preflight = func(ctx context.Context) (prepared service.VideoGenerationPreflight, err error) {
			motion, err = service.PrepareMotionVideoSource(ctx, channel, modelName, body)
			if err != nil {
				return prepared, err
			}
			if userChannelID == "" {
				prepared.VideoBillingQuote, err = service.PrepareMotionVideoBilling(ctx, channel, modelName, motion.Seconds)
				logContext.Credits = prepared.Credits
			}
			return prepared, err
		}
	} else if splitVideo {
		defer func() {
			if splitMedia != nil {
				splitMedia.Close()
			}
		}()
		preflight = func(ctx context.Context) (prepared service.VideoGenerationPreflight, err error) {
			splitMedia, err = service.PrepareSplitVideoPolicyMedia(ctx, channel, modelName, body)
			if err != nil {
				return prepared, err
			}
			prepared.Seconds = seconds
			if userChannelID == "" {
				var outputSeconds float64
				prepared.VideoBillingQuote, outputSeconds, err = service.PrepareSplitVideoBilling(ctx, channel, modelName, body, splitMedia.SourceSeconds, splitMedia.InputVideoSeconds)
				if err != nil {
					return prepared, err
				}
				logContext.Credits = prepared.Credits
				if policy.Mode == model.VideoPolicyModeEditVideo {
					prepared.Seconds = strconv.FormatFloat(outputSeconds, 'f', -1, 64)
				}
			}
			return prepared, nil
		}
	}
	task, created, err := service.SubmitVideoGeneration(r.Context(), service.VideoGenerationInput{
		UserID: user.ID, UserDisplayName: firstNonEmpty(user.DisplayName, user.Username), Model: modelName,
		ChannelID: channel.ID, UserChannelID: userChannelID, ChannelName: channel.Name,
		Source: readVideoTaskSource(r), SourceID: readVideoTaskSourceID(r), ClientTaskID: clientTaskID,
		Fingerprint: hex.EncodeToString(fingerprint[:]), Seconds: seconds, Size: size, Preflight: preflight,
		RequestBody: logContext.RequestBody, BillingPath: upstreamPath, Credits: credits,
		VerifyConfiguredMedia: splitVideo || policy.Images != nil || policy.Videos != nil || policy.Audios != nil,
		BillingRule:           billingQuote.BillingRule, BillingMode: billingQuote.BillingMode, BillingMultiplier: billingQuote.BillingMultiplier, BillingChannelFingerprint: billingQuote.BillingChannelFingerprint,
	}, func(ctx context.Context) (service.VideoSubmission, error) {
		siteHosts := []string{r.Host, r.Header.Get("X-Forwarded-Host")}
		for _, value := range []string{r.Header.Get("Origin"), r.Referer()} {
			if origin, parseErr := url.Parse(value); parseErr == nil && (origin.Scheme == "https" || origin.Scheme == "http") && origin.Host != "" {
				siteHosts = append(siteHosts, origin.Host)
			}
		}
		var stagedBody []byte
		var err error
		if source != nil {
			stagedBody, err = source.Stage(ctx, channel)
		} else if motion != nil {
			stagedBody, err = motion.Stage(ctx, channel)
		} else if splitMedia != nil {
			stagedBody, err = splitMedia.Stage(ctx, channel)
			splitMedia.Close()
		} else {
			stagedBody, err = service.StageFalEditMedia(ctx, channel, modelName, siteHosts, body)
		}
		if err != nil {
			saveAIProxyLog(logContext, 0, "", err.Error())
			return service.VideoSubmission{Rejected: true, Error: err.Error(), ErrorDetail: err.Error()}, nil
		}
		body = stagedBody
		if motion == nil {
			body, err = service.StageSeedanceVideoMedia(ctx, modelName, siteHosts, body)
			if err != nil {
				saveAIProxyLog(logContext, 0, "", err.Error())
				return service.VideoSubmission{Rejected: true, Error: err.Error(), ErrorDetail: err.Error()}, nil
			}
		}
		logContext.RequestBody = summarizeAIRequest(body, contentType)
		if motion == nil && splitMedia == nil {
			if err := service.CheckMediaContractAccess(ctx, channel, modelName, body); err != nil {
				saveAIProxyLog(logContext, 0, "", err.Error())
				return service.VideoSubmission{Rejected: true, Error: err.Error(), ErrorDetail: err.Error()}, nil
			}
		}
		if ctx.Err() != nil {
			return service.VideoSubmission{Rejected: true, Error: "提交已停止或素材核验超时，尚未调用模型"}, nil
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(body))
		if err != nil {
			return service.VideoSubmission{}, err
		}
		service.SetModelChannelAuthHeader(request, channel)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		payload, status, err := doAIRequest(request, channel)
		if err != nil {
			saveAIProxyLog(logContext, 0, "", err.Error())
			return service.VideoSubmission{}, err
		}
		if status >= http.StatusInternalServerError {
			saveAIProxyLog(logContext, status, string(payload), "上游服务端错误，提交结果不确定")
			return service.VideoSubmission{}, fmt.Errorf("上游返回 HTTP %d，提交结果不确定", status)
		}
		if status >= http.StatusBadRequest {
			message := readUpstreamAIErrorMessage(payload, status)
			saveAIProxyLog(logContext, status, string(payload), strings.TrimSpace(string(payload)))
			return service.VideoSubmission{Rejected: true, Error: message, ErrorDetail: string(payload), ResponseBody: string(payload)}, nil
		}
		transformed := transformVideoCreatePayload(payload, request, channel, modelName)
		if message := readVideoCreateErrorMessage(payload, transformed, channel, modelName); message != "" {
			saveAIProxyLog(logContext, status, string(transformed), message)
			return service.VideoSubmission{Rejected: true, Error: message, ErrorDetail: string(payload), ResponseBody: string(transformed)}, nil
		}
		parsed := parseVideoTaskPayload(transformed, modelName)
		saveAIProxyLog(logContext, status, string(transformed), "")
		return service.VideoSubmission{
			Accepted: true, UpstreamTaskID: parsed.UpstreamTaskID, UpstreamVideoID: parsed.UpstreamVideoID,
			Status: parsed.Status, Progress: parsed.Progress, Seconds: parsed.Seconds, Size: parsed.Size,
			VideoURL: parsed.VideoURL, Error: parsed.Error, ErrorDetail: parsed.ErrorDetail, ResponseBody: string(transformed),
		}, nil
	})
	if err != nil {
		log.Printf("submit video task failed: model=%s err=%v", modelName, err)
		if errors.Is(err, service.ErrVideoTaskKeyConflict) || strings.Contains(err.Error(), "算力点不足") {
			Fail(w, err.Error())
		} else if seedTranslation {
			FailError(w, err)
		} else {
			Fail(w, "AI 接口请求失败")
		}
		return
	}
	if !created {
		log.Printf("video task idempotent replay task=%s user=%s", task.ID, user.ID)
	}
	OK(w, service.VideoTaskResponse(task))
	return

}

func readVideoRequestOptions(body []byte, contentType string) (string, string) {
	payload, err := decodeDirectRequestBody(body, contentType, "视频")
	if err != nil {
		return "", ""
	}
	seconds := firstNonEmpty(readStringPath(payload, "seconds"), readStringPath(payload, "duration"))
	size := firstNonEmpty(readStringPath(payload, "size"), readStringPath(payload, "resolution"))
	return seconds, size
}

func readClientVideoTaskID(r *http.Request) string {
	id := strings.TrimSpace(r.Header.Get("X-Client-Video-Task-ID"))
	if isClientVideoTaskID(id) {
		return id
	}
	return ""
}

func readVideoTaskSource(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("X-Video-Task-Source"))
}

func readVideoTaskSourceID(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("X-Video-Task-Source-ID"))
}

func isClientVideoTaskID(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), "client_video_task_")
}

func serveAIVideoTask(w http.ResponseWriter, r *http.Request, id string) bool {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		return false
	}
	task, found, err := service.GetUserVideoTask(user.ID, id)
	if err != nil {
		log.Printf("read video task failed: id=%s user=%s err=%v", id, user.ID, err)
		Fail(w, "AI 接口请求失败")
		return true
	}
	if !found {
		return false
	}
	OK(w, service.VideoTaskResponse(task))
	return true
}

func serveGeminiVideoTaskContent(w http.ResponseWriter, r *http.Request, id string) bool {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		return false
	}
	task, found, err := service.GetUserVideoTask(user.ID, strings.TrimSpace(id))
	if err != nil || !found {
		return false
	}
	var channel model.ModelChannel
	if strings.TrimSpace(task.UserChannelID) != "" {
		channel, err = service.SelectUserLocalModelChannelForModel(task.UserID, task.Model, task.UserChannelID)
	} else {
		channel, err = service.SelectModelChannelForModel(task.Model, task.ChannelID, false)
	}
	translatedContent := task.ParameterTranslationSnapshot != "" && task.VideoURL == "" && service.IsCompletedVideoTaskStatus(task.Status)
	if err != nil || (!service.IsGeminiChannel(channel) && !translatedContent) {
		return false
	}
	if !translatedContent && strings.TrimSpace(task.VideoURL) == "" {
		Fail(w, "Gemini Veo 任务完成但没有返回视频地址")
		return true
	}
	var response *http.Response
	if translatedContent {
		response, err = service.ParameterTranslationVideoContent(r.Context(), task, channel)
	} else {
		request, requestErr := http.NewRequest(http.MethodGet, task.VideoURL, nil)
		if requestErr != nil {
			Fail(w, "视频内容下载失败")
			return true
		}
		service.SetModelChannelAuthHeader(request, channel)
		response, err = service.HTTPClientForChannel(channel).Do(request)
	}
	if err != nil {
		Fail(w, "视频内容下载失败")
		return true
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest {
		Fail(w, readUpstreamAIErrorMessage(nil, response.StatusCode))
		return true
	}
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
	return true
}

func pollVideoTaskFromUpstream(ctx context.Context, task model.VideoTask) (service.VideoTaskPollUpdate, error) {
	var channel model.ModelChannel
	var err error
	if strings.TrimSpace(task.UserChannelID) != "" {
		channel, err = service.SelectUserLocalModelChannelForModel(task.UserID, task.Model, task.UserChannelID)
	} else {
		channel, err = service.SelectModelChannelForModel(task.Model, task.ChannelID, false)
	}
	if err != nil {
		return service.VideoTaskPollUpdate{}, err
	}
	if task.ParameterTranslationSnapshot != "" {
		update, err := service.PollParameterTranslationVideo(ctx, task, channel)
		if err != nil || service.IsCompletedVideoTaskStatus(update.Status) || service.IsFailedVideoTaskStatus(update.Status) {
			startedAt, _ := time.Parse(time.RFC3339Nano, task.CreatedAt)
			message := firstNonEmpty(update.Error, update.ErrorDetail)
			if err != nil {
				message = err.Error()
			}
			saveAIProxyLog(aiLogContext{StartedAt: startedAt, OutcomeKnown: true, Endpoint: "/videos/" + task.ID, Method: http.MethodGet, Model: task.Model, Channel: channel, UserID: task.UserID, UserDisplayName: task.UserDisplayName, RequestBody: fmt.Sprintf(`{"taskId":%q}`, task.ID)}, update.StatusCode, update.ResponseBody, message)
		}
		return update, err
	}
	pollID := firstNonEmpty(task.UpstreamTaskID, task.ID)
	if isAIProtocolVideoID(task.Model, task.UpstreamVideoID) {
		pollID = task.UpstreamVideoID
	}
	if strings.TrimSpace(pollID) == "" {
		return service.VideoTaskPollUpdate{}, errors.New("视频任务缺少上游任务 ID")
	}
	endpoint := "/videos/" + pollID
	upstreamPath := resolveAIProxyPath(channel, task.Model, endpoint)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, resolveAIProxyURL(channel, task.Model, upstreamPath), nil)
	if err != nil {
		return service.VideoTaskPollUpdate{}, err
	}
	service.SetModelChannelAuthHeader(request, channel)
	startedAt := time.Now()
	if createdAt, err := time.Parse(time.RFC3339Nano, task.CreatedAt); err == nil {
		startedAt = createdAt
	}
	logContext := aiLogContext{
		StartedAt:       startedAt,
		Endpoint:        endpoint,
		Method:          http.MethodGet,
		Model:           task.Model,
		Channel:         channel,
		UserID:          task.UserID,
		UserDisplayName: task.UserDisplayName,
		RequestBody:     fmt.Sprintf(`{"taskId":%q}`, pollID),
	}
	payload, status, err := doAIRequest(request, channel)
	if err != nil {
		return service.VideoTaskPollUpdate{}, err
	}
	if service.IsUCloudChannel(channel) {
		var result map[string]any
		if status >= http.StatusBadRequest || json.Unmarshal(payload, &result) != nil || readStringPath(result, "task.status") == "" {
			return service.VideoTaskPollUpdate{}, errors.New(firstNonEmpty(service.UCloudError(payload), readUpstreamAIErrorMessage(payload, status)))
		}
	}
	if status >= http.StatusBadRequest {
		message := readUpstreamAIErrorMessage(payload, status)
		if status == http.StatusTooManyRequests || status >= http.StatusInternalServerError {
			return service.VideoTaskPollUpdate{Status: task.Status, ErrorDetail: message, ResponseBody: string(payload), Retryable: true}, nil
		}
		saveAIProxyLog(logContext, status, string(payload), strings.TrimSpace(string(payload)))
		return service.VideoTaskPollUpdate{Status: "failed", Error: message, ErrorDetail: message, ResponseBody: string(payload)}, nil
	}
	transformed := transformVideoStatusPayload(payload, request, channel, task.Model)
	parsed := parseVideoTaskPayload(transformed, task.Model)
	if service.IsArkChannel(channel) && parsed.Status == "expired" {
		parsed.Status = "failed"
	}
	if parsed.Status == "failed" && parsed.Error == "" {
		parsed.Error = firstNonEmpty(parsed.ErrorDetail, "视频任务生成失败")
	}
	if errMessage := readVideoStatusErrorMessage(payload, transformed, channel, task.Model); errMessage != "" {
		if parsed.Error == "" {
			parsed.Error = errMessage
		}
		parsed.Status = "failed"
	}
	if parsed.ErrorDetail == "" && len(payload) > 0 && parsed.Error != "" {
		parsed.ErrorDetail = string(payload)
	}
	if service.IsCompletedVideoTaskStatus(parsed.Status) || service.IsFailedVideoTaskStatus(parsed.Status) {
		saveAIProxyLog(logContext, status, string(transformed), firstNonEmpty(parsed.Error, ""))
	}
	return service.VideoTaskPollUpdate{
		Status:       parsed.Status,
		Progress:     parsed.Progress,
		Seconds:      parsed.Seconds,
		Size:         parsed.Size,
		VideoURL:     parsed.VideoURL,
		Error:        parsed.Error,
		ErrorDetail:  parsed.ErrorDetail,
		ResponseBody: string(transformed),
		Phase:        parsed.Phase,
	}, nil
}

func normalizeVideoCreateBody(body []byte, contentType string, modelName string, channel model.ModelChannel, upstreamPath string) ([]byte, string, error) {
	prepared, _, err := prepareAIProtocolRequest(aiProtocolRequest{
		mode: aiProtocolVideoRequest, body: body, contentType: contentType, modelName: modelName,
		channel: channel, endpoint: "/videos", path: upstreamPath,
	})
	return prepared.body, prepared.contentType, err
}

func doAIRequest(request *http.Request, channel model.ModelChannel) ([]byte, int, error) {
	response, err := service.HTTPClientForChannel(channel).Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if response.StatusCode >= http.StatusBadRequest && service.IsTokenDanceChannel(channel) {
		if message := service.TokenDanceRecoveryMessage(response.Header.Get("TokenDance-Recovery-Action")); message != "" {
			payload, _ = json.Marshal(map[string]any{"error": map[string]any{"message": message}})
		}
	}
	return payload, response.StatusCode, nil
}

func transformVideoCreatePayload(payload []byte, request *http.Request, channel model.ModelChannel, modelName string) []byte {
	return transformAIProtocolVideoPayload(payload, request, channel, modelName, false)
}

func transformVideoStatusPayload(payload []byte, request *http.Request, channel model.ModelChannel, modelName string) []byte {
	return transformAIProtocolVideoPayload(payload, request, channel, modelName, true)
}

func transformGeminiVideoTaskResponse(payload []byte) ([]byte, bool) {
	var root map[string]any
	if len(payload) == 0 || json.Unmarshal(payload, &root) != nil {
		return nil, false
	}
	name := readStringPath(root, "name")
	done, _ := root["done"].(bool)
	videoURL := findFirstHTTPURL(root)
	errorMessage := firstNonEmpty(readStringPath(root, "error.message"))
	status := "processing"
	progress := 0
	if errorMessage != "" {
		status = "failed"
	} else if done && videoURL != "" {
		status = "completed"
		progress = 100
	} else if done {
		status = "failed"
		errorMessage = "Gemini Veo 任务完成但没有返回视频地址"
	}
	transformed, err := json.Marshal(map[string]any{
		"id":        name,
		"task_id":   name,
		"status":    status,
		"progress":  progress,
		"video_url": videoURL,
		"error":     map[string]any{"message": errorMessage},
	})
	return transformed, err == nil
}

func readVideoCreateErrorMessage(raw []byte, transformed []byte, channel model.ModelChannel, modelName string) string {
	return firstNonEmpty(readAIProtocolVideoError(raw, channel, modelName, false), readProviderPayloadError(raw), readNormalizedVideoError(transformed))
}

func readVideoStatusErrorMessage(raw []byte, transformed []byte, channel model.ModelChannel, modelName string) string {
	return firstNonEmpty(readAIProtocolVideoError(raw, channel, modelName, true), readProviderPayloadError(raw), readNormalizedVideoError(transformed))
}

type parsedVideoTaskPayload struct {
	UpstreamTaskID  string
	UpstreamVideoID string
	Status          string
	Progress        int
	Seconds         string
	Size            string
	VideoURL        string
	Error           string
	ErrorDetail     string
	Phase           string
}

func parseVideoTaskPayload(payload []byte, modelName string) parsedVideoTaskPayload {
	var root any
	if len(payload) == 0 || json.Unmarshal(payload, &root) != nil {
		return parsedVideoTaskPayload{Status: "processing"}
	}
	data := normalizeVideoPayloadMap(root)
	result := parsedVideoTaskPayload{
		UpstreamTaskID:  firstNonEmpty(readStringPath(data, "task_id"), readStringPath(data, "taskId"), readStringPath(data, "id"), readStringPath(data, "request_id")),
		UpstreamVideoID: firstNonEmpty(readStringPath(data, "video_id"), readStringPath(data, "videoId")),
		Status:          service.NormalizeVideoTaskStatus(firstNonEmpty(readStringPath(data, "status"), readStringPath(data, "state"), readStringPath(data, "task_status"))),
		Progress:        readIntPath(data, "progress"),
		Seconds:         firstNonEmpty(readStringPath(data, "seconds"), readStringPath(data, "duration")),
		Size:            firstNonEmpty(readStringPath(data, "size"), readSizeFromDimensions(data)),
		VideoURL:        firstNonEmpty(readStringPath(data, "video_url"), readStringPath(data, "url"), readStringPath(data, "video.url"), readStringPath(data, "remixed_from_video_id"), readStringPath(data, "output_url"), readStringPath(data, "download_url"), readStringPath(data, "content.video_url"), findFirstHTTPURL(data)),
		Error:           firstNonEmpty(readStringPath(data, "error.message"), readStringPath(data, "error")),
		ErrorDetail:     firstNonEmpty(readStringPath(data, "error_detail"), readStringPath(data, "errorDetail")),
		Phase:           firstNonEmpty(readStringPath(data, "phase")),
	}
	if result.UpstreamTaskID == result.UpstreamVideoID && strings.HasPrefix(result.UpstreamVideoID, "video_") {
		result.UpstreamTaskID = ""
	}
	if result.Status == "" {
		result.Status = "processing"
	}
	if result.VideoURL != "" {
		result.Status = "completed"
		result.Progress = 100
	}
	if result.Status == "failed" && result.Error == "" {
		result.Error = firstNonEmpty(readStringPath(data, "message"), readStringPath(data, "msg"), "视频任务生成失败")
	}
	if result.UpstreamVideoID == "" && isAIProtocolVideoID(modelName, result.VideoURL) {
		result.UpstreamVideoID = result.VideoURL
	}
	if result.Error != "" {
		result.ErrorDetail = string(payload)
	}
	return result
}

func normalizeVideoPayloadMap(value any) map[string]any {
	switch typed := value.(type) {
	case map[string]any:
		if data, ok := typed["data"].(map[string]any); ok {
			for key, item := range typed {
				if _, exists := data[key]; !exists {
					data[key] = item
				}
			}
			return data
		}
		if data, ok := typed["data"].([]any); ok && len(data) > 0 {
			if item, ok := data[0].(map[string]any); ok {
				for key, value := range typed {
					if _, exists := item[key]; !exists {
						item[key] = value
					}
				}
				return item
			}
		}
		return typed
	default:
		return map[string]any{}
	}
}

func readNormalizedVideoError(payload []byte) string {
	parsed := parseVideoTaskPayload(payload, "")
	if parsed.Status == "failed" || parsed.Error != "" {
		return firstNonEmpty(parsed.Error, "视频任务生成失败")
	}
	return ""
}

func readProviderPayloadError(payload []byte) string {
	var value map[string]any
	if len(payload) == 0 || json.Unmarshal(payload, &value) != nil {
		return ""
	}
	code, hasCode := value["code"]
	if !hasCode {
		return ""
	}
	successCode := false
	switch typed := code.(type) {
	case float64:
		successCode = typed == 0 || typed == 200
	case string:
		text := strings.TrimSpace(strings.ToLower(typed))
		successCode = text == "" || text == "0" || text == "200" || text == "success" || text == "ok"
	default:
		successCode = false
	}
	if successCode {
		return ""
	}
	return firstNonEmpty(readStringPath(value, "error.message"), readStringPath(value, "error"), readStringPath(value, "message"), readStringPath(value, "msg"), fmt.Sprint(code))
}

func readStringPath(data map[string]any, path string) string {
	var current any = data
	for _, part := range strings.Split(path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = m[part]
	}
	return strings.TrimSpace(toStringSafe(current))
}

func readIntPath(data map[string]any, key string) int {
	value := data[key]
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case json.Number:
		number, _ := typed.Int64()
		return int(number)
	case string:
		var number int
		_, _ = fmt.Sscanf(strings.TrimSpace(typed), "%d", &number)
		return number
	default:
		return 0
	}
}

func readSizeFromDimensions(data map[string]any) string {
	width := readIntPath(data, "width")
	height := readIntPath(data, "height")
	if width > 0 && height > 0 {
		return fmt.Sprintf("%dx%d", width, height)
	}
	return ""
}

func findFirstHTTPURL(value any) string {
	switch typed := value.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") {
			return text
		}
		var parsed any
		if json.Unmarshal([]byte(text), &parsed) == nil {
			return findFirstHTTPURL(parsed)
		}
	case []any:
		for _, item := range typed {
			if url := findFirstHTTPURL(item); url != "" {
				return url
			}
		}
	case map[string]any:
		for _, key := range []string{"uri", "url", "video_url", "videoUrl", "download_url", "downloadUrl", "output_url", "outputUrl", "resultUrls", "result_urls", "videoUrls", "video_urls", "urls", "videos", "video_result", "video", "generatedSamples", "generateVideoResponse", "response", "data", "result", "metadata"} {
			if url := findFirstHTTPURL(typed[key]); url != "" {
				return url
			}
		}
	}
	return ""
}

func refundVideoCredits(userID string, modelName string, credits float64, endpoint string) {
	if err := service.RefundUserCredits(userID, modelName, credits, endpoint); err != nil {
		log.Printf("AI video refund credits failed: user=%s model=%s credits=%g err=%v", userID, modelName, credits, err)
	}
}
