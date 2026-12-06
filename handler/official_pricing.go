package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/tigerowo/infinite-canvas/service"
)

func AdminChannelPrices(w http.ResponseWriter, r *http.Request) {
	var input adminChannelActionRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || len(input.Channel.Models) == 0 || len(input.Channel.Models) > 10 {
		Fail(w, "每次请选择 1 到 10 个模型")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 110*time.Second)
	defer cancel()
	rows, err := service.AdminChannelPrices(ctx, input.Index, input.Channel)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, rows)
}
