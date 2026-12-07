package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"strings"

	"github.com/tigerowo/infinite-canvas/service"
)

// Read billing parameters from the submitted payload. Multipart uploads do not
// need to be copied or converted into data URLs to count the requested outputs.
func preparedImageBillingPayload(prepared aiProtocolRequest) (map[string]any, error) {
	payload := map[string]any{}
	if !strings.HasPrefix(strings.ToLower(prepared.contentType), "multipart/form-data") {
		if err := json.Unmarshal(prepared.body, &payload); err != nil || payload == nil {
			return nil, fmt.Errorf("无法核对图片生成参数")
		}
		if service.IsReplicateChannel(prepared.channel) || isKIEChannel(prepared.channel, prepared.modelName) && isKIECreateTaskPath(prepared.path) {
			if input, ok := payload["input"].(map[string]any); ok {
				return input, nil
			}
		}
		return payload, nil
	}
	_, params, err := mime.ParseMediaType(prepared.contentType)
	if err != nil {
		return nil, fmt.Errorf("无法核对图片表单参数")
	}
	form, err := multipart.NewReader(bytes.NewReader(prepared.body), params["boundary"]).ReadForm(32 << 20)
	if err != nil {
		return nil, fmt.Errorf("无法核对图片表单参数")
	}
	defer form.RemoveAll()
	for _, field := range []string{"n", "num_images", "num_outputs", "resolution_name", "resolution", "image_resolution", "size"} {
		values := form.Value[field]
		if len(values) > 1 || len(form.File[field]) > 0 {
			return nil, fmt.Errorf("图片表单中的 %s 参数无效", field)
		}
		if len(values) == 1 {
			payload[field] = strings.TrimSpace(values[0])
		}
	}
	return payload, nil
}
