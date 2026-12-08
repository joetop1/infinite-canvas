package service

import (
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
	"gorm.io/gorm"
)

var redlineAssetTypes = []string{
	"image/jpeg", "image/png", "image/webp", "image/gif",
	"video/mp4", "video/quicktime", "video/webm",
}

type RedlineAsset struct {
	ID        string `json:"id"`
	Mime      string `json:"mime"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"created_at"`
}

func redlineAsset(object model.StorageObject) RedlineAsset {
	return RedlineAsset{ID: object.ID, Mime: object.MimeType, Bytes: object.Bytes, CreatedAt: object.CreatedAt}
}

func RedlineAssetOwner(identity string) (string, error) {
	owner, found, err := repository.GetUserByID("casdoor-" + identity)
	if err != nil {
		return "", err
	}
	if !found || owner.CasdoorID != identity || owner.Status != model.UserStatusActive {
		return "", gorm.ErrRecordNotFound
	}
	return owner.ID, nil
}

func ListRedlineAssets(owner string, page int) ([]RedlineAsset, bool, error) {
	const size = 24
	objects, err := repository.RedlineStorageObjects(owner, redlineAssetTypes, (page-1)*size, size+1)
	if err != nil {
		return nil, false, err
	}
	assets := make([]RedlineAsset, 0, min(len(objects), size))
	for _, object := range objects[:min(len(objects), size)] {
		assets = append(assets, redlineAsset(object))
	}
	return assets, len(objects) > size, nil
}

func ownedRedlineAsset(owner, id string) (model.StorageObject, error) {
	key, err := uuid.Parse(id)
	if err != nil || key.String() != id {
		return model.StorageObject{}, gorm.ErrRecordNotFound
	}
	object, err := repository.GetStorageObject(id)
	if err != nil {
		return model.StorageObject{}, err
	}
	if object.CreatedBy != owner || object.DeletedAt != "" || object.Bytes <= 0 ||
		!slices.Contains(redlineAssetTypes, object.MimeType) {
		return model.StorageObject{}, gorm.ErrRecordNotFound
	}
	return object, nil
}

func ReadRedlineAsset(owner, id string) (RedlineAsset, error) {
	object, err := ownedRedlineAsset(owner, id)
	return redlineAsset(object), err
}

func DownloadRedlineAsset(owner, id, rangeHeader string) (DownloadedStorageObject, error) {
	object, err := ownedRedlineAsset(owner, id)
	if err != nil {
		return DownloadedStorageObject{}, err
	}
	download, err := downloadStorageObject(object, rangeHeader)
	if err != nil {
		return DownloadedStorageObject{}, errors.New("Canvas 素材存储暂时无法读取")
	}
	return download, nil
}
