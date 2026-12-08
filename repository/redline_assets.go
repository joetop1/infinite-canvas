package repository

import "github.com/tigerowo/infinite-canvas/model"

func RedlineStorageObjects(owner string, mimeTypes []string, offset, limit int) ([]model.StorageObject, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var objects []model.StorageObject
	err = db.Select("id", "mime_type", "bytes", "created_at").
		Where("created_by = ? AND mime_type IN ? AND bytes > 0 AND deleted_at = ''", owner, mimeTypes).
		Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&objects).Error
	return objects, err
}
