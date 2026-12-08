package handler

import (
	"encoding/json"
	"net/http"

	"github.com/tigerowo/infinite-canvas/service"
)

func AdminTranslateModelDescription(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Protocol string `json:"protocol"`
		Model    string `json:"model"`
		Original string `json:"original"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<10)).Decode(&request); err != nil {
		Fail(w, "模型简介请求无效")
		return
	}
	translation, err := service.AdminTranslateModelDescription(r.Context(), request.Protocol, request.Model, request.Original)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, translation)
}
