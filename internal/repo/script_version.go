package repo

import (
	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/model"
	"gorm.io/gorm"
)

type ScriptVersionRepo struct{}

func WithByVersion(version uint) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("version = ?", version)
	}
}

func (u *ScriptVersionRepo) Create(version *model.ScriptVersion) error {
	return database.DB.Create(version).Error
}

func (u *ScriptVersionRepo) Get(opts ...DBOption) (model.ScriptVersion, error) {
	var version model.ScriptVersion
	db := database.DB
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.First(&version).Error
	return version, err
}

func (u *ScriptVersionRepo) List(opts ...DBOption) ([]model.ScriptVersion, error) {
	var versions []model.ScriptVersion
	db := database.DB.Model(&model.ScriptVersion{})
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.Order("version desc").Find(&versions).Error
	return versions, err
}

func (u *ScriptVersionRepo) Delete(opts ...DBOption) error {
	db := database.DB.Model(&model.ScriptVersion{})
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.ScriptVersion{}).Error
}
