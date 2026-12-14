package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/model"
	"github.com/2panel-dev/2panel/internal/repo"
)

var scriptVersionRepo repo.ScriptVersionRepo

func snapshotScriptVersion(script model.ScriptLibrary, changeNote string) error {
	next := script.Version + 1
	version := model.ScriptVersion{
		ScriptID:    script.ID,
		Version:     next,
		Name:        script.Name,
		Description: script.Description,
		Script:      script.Script,
		Params:      script.Params,
		Env:         script.Env,
		Executor:    script.Executor,
		WorkDir:     script.WorkDir,
		Timeout:     script.Timeout,
		ChangeNote:  changeNote,
	}
	if err := scriptVersionRepo.Create(&version); err != nil {
		return err
	}
	return scriptLibraryRepo.Update(script.ID, map[string]interface{}{"version": next})
}

func (u *ScriptService) ListVersions(scriptID uint) ([]dto.ScriptVersionInfo, error) {
	if _, err := scriptLibraryRepo.Get(repo.WithByID(scriptID)); err != nil {
		return nil, fmt.Errorf("script not found")
	}
	versions, err := scriptVersionRepo.List(repo.WithByScriptID(scriptID))
	if err != nil {
		return nil, err
	}
	items := make([]dto.ScriptVersionInfo, 0, len(versions))
	for _, version := range versions {
		items = append(items, dto.ScriptVersionInfo{
			ID:          version.ID,
			ScriptID:    version.ScriptID,
			Version:     version.Version,
			Name:        version.Name,
			Description: version.Description,
			Script:      version.Script,
			ChangeNote:  version.ChangeNote,
			CreatedAt:   version.CreatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return items, nil
}

func (u *ScriptService) DiffVersions(scriptID, fromVersion, toVersion uint) (dto.ScriptDiff, error) {
	from, err := scriptVersionRepo.Get(repo.WithByScriptID(scriptID), repo.WithByVersion(fromVersion))
	if err != nil {
		return dto.ScriptDiff{}, fmt.Errorf("source version not found")
	}
	to, err := scriptVersionRepo.Get(repo.WithByScriptID(scriptID), repo.WithByVersion(toVersion))
	if err != nil {
		return dto.ScriptDiff{}, fmt.Errorf("target version not found")
	}
	return dto.ScriptDiff{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Lines:       diffLines(from.Script, to.Script),
	}, nil
}

func (u *ScriptService) Rollback(scriptID, version uint, changeNote string) error {
	script, err := scriptLibraryRepo.Get(repo.WithByID(scriptID))
	if err != nil {
		return fmt.Errorf("script not found")
	}
	target, err := scriptVersionRepo.Get(repo.WithByScriptID(scriptID), repo.WithByVersion(version))
	if err != nil {
		return fmt.Errorf("script version not found")
	}
	if strings.TrimSpace(changeNote) == "" {
		changeNote = fmt.Sprintf("rollback to v%d", version)
	}
	vars := map[string]interface{}{
		"name":        target.Name,
		"description": target.Description,
		"script":      target.Script,
		"params":      target.Params,
		"env":         target.Env,
		"executor":    target.Executor,
		"work_dir":    target.WorkDir,
		"timeout":     target.Timeout,
	}
	if err := scriptLibraryRepo.Update(scriptID, vars); err != nil {
		return err
	}
	script.Name = target.Name
	script.Description = target.Description
	script.Script = target.Script
	script.Params = target.Params
	script.Env = target.Env
	script.Executor = target.Executor
	script.WorkDir = target.WorkDir
	script.Timeout = target.Timeout
	return snapshotScriptVersion(script, changeNote)
}

// diffLines is a small, deterministic line diff (common prefix/suffix plus a
// replace block). It avoids an external dependency and is enough for script
// review in the UI.
func diffLines(oldText, newText string) []dto.ScriptDiffLine {
	oldLines := strings.Split(strings.ReplaceAll(oldText, "\r\n", "\n"), "\n")
	newLines := strings.Split(strings.ReplaceAll(newText, "\r\n", "\n"), "\n")
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	endOld, endNew := len(oldLines), len(newLines)
	for endOld > start && endNew > start && oldLines[endOld-1] == newLines[endNew-1] {
		endOld--
		endNew--
	}
	out := make([]dto.ScriptDiffLine, 0, (endOld-start)+(endNew-start)+start)
	for i := 0; i < start; i++ {
		out = append(out, dto.ScriptDiffLine{Kind: "keep", Text: oldLines[i]})
	}
	for i := start; i < endOld; i++ {
		out = append(out, dto.ScriptDiffLine{Kind: "del", Text: oldLines[i]})
	}
	for i := start; i < endNew; i++ {
		out = append(out, dto.ScriptDiffLine{Kind: "add", Text: newLines[i]})
	}
	for i := endOld; i < len(oldLines); i++ {
		out = append(out, dto.ScriptDiffLine{Kind: "keep", Text: oldLines[i]})
	}
	return out
}

func ensureVersionTimestamp(t time.Time) string {
	return t.Format("2006-01-02 15:04:05")
}
