package repo

import (
	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/model"
)

type SettingRepo struct{}

func (u *SettingRepo) Get(key string) (model.Setting, error) {
	var setting model.Setting
	err := database.DB.First(&setting, "key = ?", key).Error
	return setting, err
}

func (u *SettingRepo) Set(key, value string) error {
	setting := model.Setting{Key: key, Value: value}
	return database.DB.Where("key = ?", key).Save(&setting).Error
}

// Delete removes a single setting row.
func (u *SettingRepo) Delete(key string) error {
	return database.DB.Where("key = ?", key).Delete(&model.Setting{}).Error
}

// DeletePrefix removes every setting whose key starts with the given prefix.
func (u *SettingRepo) DeletePrefix(prefix string) error {
	return database.DB.Where("key LIKE ?", prefix+"%").Delete(&model.Setting{}).Error
}

// ListByPrefix returns every setting whose key starts with the given prefix,
// ordered by key. It is used to reload persisted session tokens on startup.
func (u *SettingRepo) ListByPrefix(prefix string) ([]model.Setting, error) {
	var settings []model.Setting
	err := database.DB.Where("key LIKE ?", prefix+"%").Order("key asc").Find(&settings).Error
	return settings, err
}
