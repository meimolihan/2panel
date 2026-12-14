package handler

import (
	"net/http"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/service"
)

var notifyService service.NotifyService

type NotifyApi struct{}

func (a *NotifyApi) LoadConfig(w http.ResponseWriter, r *http.Request) {
	SuccessWithData(w, notifyService.LoadConfig())
}

func (a *NotifyApi) SaveConfig(w http.ResponseWriter, r *http.Request) {
	var req dto.BarkConfig
	if err := decode(&req, w, r); err != nil {
		return
	}
	if err := notifyService.SaveConfig(req); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}

func (a *NotifyApi) Test(w http.ResponseWriter, r *http.Request) {
	if err := notifyService.Test(); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}

func (a *NotifyApi) LoadChannels(w http.ResponseWriter, _ *http.Request) {
	data, err := notifyService.LoadChannels()
	if err != nil {
		InternalServer(w, err)
		return
	}
	SuccessWithData(w, data)
}

func (a *NotifyApi) SaveChannels(w http.ResponseWriter, r *http.Request) {
	var req []dto.NotifyChannelConfig
	if err := decode(&req, w, r); err != nil {
		return
	}
	if err := notifyService.SaveChannels(req); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}

func (a *NotifyApi) LoadPolicy(w http.ResponseWriter, _ *http.Request) {
	SuccessWithData(w, notifyService.LoadPolicy())
}

func (a *NotifyApi) SavePolicy(w http.ResponseWriter, r *http.Request) {
	var req dto.NotifyPolicyConfig
	if err := decode(&req, w, r); err != nil {
		return
	}
	if err := notifyService.SavePolicy(req); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}

func (a *NotifyApi) TestChannel(w http.ResponseWriter, r *http.Request) {
	var req dto.NotifyDispatchReq
	if err := decode(&req, w, r); err != nil {
		return
	}
	if req.Title == "" {
		req.Title = "2Panel 渠道测试"
	}
	if req.Content == "" {
		req.Content = "通知渠道配置正常"
	}
	if err := notifyService.DispatchNotification("info", req.Title, req.Content, "notify:test", req.Channels); err != nil {
		Error(w, http.StatusBadRequest, err)
		return
	}
	Success(w)
}
