package handler

import (
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/service"
	"gorm.io/gorm"
)

var redlineIdentity = regexp.MustCompile(`^[a-f0-9]{64}$`)
var redlineRange = regexp.MustCompile(`^bytes=(?:[0-9]{1,18}-[0-9]{0,18}|-[0-9]{1,18})$`)

func redlineOwner(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	token := config.Cfg.RedlineAssetToken
	if !redlineIdentity.MatchString(token) {
		FailWithStatus(w, http.StatusServiceUnavailable, "接口尚未启用")
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		FailWithStatus(w, http.StatusUnauthorized, "接口凭证无效")
		return "", false
	}
	identity := r.Header.Get("X-Redline-Identity")
	if !redlineIdentity.MatchString(identity) {
		FailWithStatus(w, http.StatusBadRequest, "账号标识无效")
		return "", false
	}
	owner, err := service.RedlineAssetOwner(identity)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		FailWithStatus(w, http.StatusNotFound, "该统一账号尚未启用 Canvas")
		return "", false
	}
	if err != nil {
		FailWithStatus(w, http.StatusServiceUnavailable, "暂时无法读取 Canvas 账号")
		return "", false
	}
	return owner, true
}

func RedlineAssets(w http.ResponseWriter, r *http.Request) {
	owner, ok := redlineOwner(w, r)
	if !ok {
		return
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 10000 {
			FailWithStatus(w, http.StatusBadRequest, "页码无效")
			return
		}
	}
	assets, more, err := service.ListRedlineAssets(owner, page)
	if err != nil {
		FailWithStatus(w, http.StatusServiceUnavailable, "暂时无法读取素材")
		return
	}
	OK(w, map[string]any{"items": assets, "has_more": more})
}

func RedlineAsset(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := redlineOwner(w, r)
	if !ok {
		return
	}
	asset, err := service.ReadRedlineAsset(owner, id)
	if err != nil {
		redlineAssetError(w, err)
		return
	}
	OK(w, asset)
}

func RedlineAssetContent(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := redlineOwner(w, r)
	if !ok {
		return
	}
	byteRange := r.Header.Get("Range")
	if byteRange != "" && !redlineRange.MatchString(byteRange) {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	download, err := service.DownloadRedlineAsset(owner, id, byteRange)
	if err != nil {
		redlineAssetError(w, err)
		return
	}
	defer download.Stream.Close()
	w.Header().Set("Content-Type", download.Object.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if download.AcceptRanges {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	if download.ContentRange != "" {
		w.Header().Set("Content-Range", download.ContentRange)
	}
	if download.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(download.ContentLength, 10))
	}
	if download.StatusCode != 0 {
		w.WriteHeader(download.StatusCode)
	}
	_, _ = io.Copy(w, download.Stream)
}

func redlineAssetError(w http.ResponseWriter, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		FailWithStatus(w, http.StatusNotFound, "素材不存在")
		return
	}
	FailWithStatus(w, http.StatusServiceUnavailable, "暂时无法读取素材")
}
