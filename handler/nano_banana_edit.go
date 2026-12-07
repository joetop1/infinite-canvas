package handler

import (
	"encoding/json"
	"errors"

	"github.com/tigerowo/infinite-canvas/service"
)

func nanoBanana21EditCredits(modelName string, body []byte) (float64, error) {
	var input struct {
		Resolution string `json:"resolution"`
		Count      int    `json:"num_images"`
	}
	if err := json.Unmarshal(body, &input); err != nil || input.Resolution == "" || input.Count < 1 || input.Count > 4 {
		return 0, errors.New("无法核对 Nano Banana 2.1 Edit 的出图规格")
	}
	rate, err := service.ModelCost(modelName, input.Resolution)
	if err != nil {
		return 0, errors.New("暂时无法读取 Nano Banana 2.1 Edit 的算力点单价")
	}
	if rate <= 0 {
		return 0, errors.New("Nano Banana 2.1 Edit 尚未配置算力点单价，请联系管理员设置")
	}
	return rate * float64(input.Count), nil
}
