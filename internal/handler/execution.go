package handler

import (
	"net/http"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/service"
)

var executionService service.ExecutionService

type ExecutionApi struct{}

func (a *ExecutionApi) Search(w http.ResponseWriter, r *http.Request) {
	var req dto.ExecutionSearch
	if err := decode(&req, w, r); err != nil {
		return
	}
	total, items, err := executionService.Search(req)
	if err != nil {
		InternalServer(w, err)
		return
	}
	SuccessWithData(w, dto.PageResult{Items: items, Total: total})
}

func (a *ExecutionApi) Stats(w http.ResponseWriter, _ *http.Request) {
	stats, err := executionService.Stats()
	if err != nil {
		InternalServer(w, err)
		return
	}
	SuccessWithData(w, stats)
}

func (a *ExecutionApi) Running(w http.ResponseWriter, _ *http.Request) {
	items, err := executionService.Running()
	if err != nil {
		InternalServer(w, err)
		return
	}
	SuccessWithData(w, items)
}

func (a *ExecutionApi) SearchLogs(w http.ResponseWriter, r *http.Request) {
	var req dto.LogSearchReq
	if err := decode(&req, w, r); err != nil {
		return
	}
	items, err := executionService.SearchLogs(req)
	if err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	SuccessWithData(w, items)
}

func (a *ExecutionApi) ExportLog(w http.ResponseWriter, r *http.Request) {
	var req dto.ExecutionActionReq
	if err := decode(&req, w, r); err != nil {
		return
	}
	content, err := executionService.ExportLog(req.TaskID)
	if err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	SuccessWithData(w, content)
}

func (a *ExecutionApi) Stop(w http.ResponseWriter, r *http.Request) {
	var req dto.ExecutionActionReq
	if err := decode(&req, w, r); err != nil {
		return
	}
	if err := executionService.Stop(req); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}

func (a *ExecutionApi) Rerun(w http.ResponseWriter, r *http.Request) {
	var req dto.ExecutionActionReq
	if err := decode(&req, w, r); err != nil {
		return
	}
	if err := executionService.Rerun(req); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}
