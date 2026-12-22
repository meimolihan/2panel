package server

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/2panel-dev/2panel/internal/handler"
)

//go:embed all:web
var webFS embed.FS

func New() http.Handler {
	mux := http.NewServeMux()

	// healthz is intentionally unauthenticated and returns a constant
	// payload so container/LB probes never see version details; those
	// stay behind the authenticated /api/version route.
	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	})

	cronjobs := "/api/cronjobs"
	cronApi := handler.BaseApi.CronjobApi
	authApi := handler.BaseApi.AuthApi
	scriptApi := handler.BaseApi.ScriptApi
	groupApi := handler.BaseApi.GroupApi
	upgradeApi := handler.BaseApi.UpgradeApi
	watchApi := handler.BaseApi.FileWatchApi
	accountApi := handler.BaseApi.AccountApi
	notifyApi := handler.BaseApi.NotifyApi
	executionApi := handler.BaseApi.ExecutionApi
	{
		mux.HandleFunc("POST /api/version", handler.AuthMiddleware(upgradeApi.Version))
		mux.HandleFunc("POST /api/upgrade/check", handler.AuthMiddleware(upgradeApi.Check))
		mux.HandleFunc("POST /api/upgrade", handler.AuthMiddleware(upgradeApi.Upgrade))
		mux.HandleFunc("POST /api/upgrade/status", handler.AuthMiddleware(upgradeApi.Status))
		mux.HandleFunc("POST /api/system/restart", handler.AuthMiddleware(upgradeApi.Restart))
		mux.HandleFunc("POST /api/accounts", handler.AuthMiddleware(accountApi.List))

		mux.HandleFunc("POST /api/auth/status", authApi.Status)
		mux.HandleFunc("POST /api/auth/login", authApi.Login)
		mux.HandleFunc("POST /api/auth/logout", authApi.Logout)
		mux.HandleFunc("POST /api/auth/change-password", handler.AuthMiddleware(authApi.ChangePassword))
		mux.HandleFunc("POST /api/auth/me", handler.AuthMiddleware(authApi.Me))
		mux.HandleFunc("POST /api/auth/backup", handler.AuthMiddleware(authApi.Backup))
		// GET variant: a plain navigation lets the browser stream the zip
		// straight from the server. The frontend previously fetched the body
		// and re-wrapped it in a blob: URL, which browsers flag as an
		// insecure-context download on plain HTTP deployments.
		mux.HandleFunc("GET /api/auth/backup", handler.AuthMiddleware(authApi.Backup))
		// HEAD probes backup availability without transferring the archive.
		mux.HandleFunc("HEAD /api/auth/backup", handler.AuthMiddleware(authApi.Backup))
		mux.HandleFunc("POST /api/auth/restore", handler.AuthMiddleware(authApi.Restore))

		mux.HandleFunc("POST "+cronjobs, handler.AuthMiddleware(cronApi.Create))
		mux.HandleFunc("POST "+cronjobs+"/search", handler.AuthMiddleware(cronApi.Search))
		mux.HandleFunc("POST "+cronjobs+"/stats", handler.AuthMiddleware(cronApi.Stats))
		mux.HandleFunc("POST "+cronjobs+"/load/info", handler.AuthMiddleware(cronApi.LoadInfo))
		mux.HandleFunc("POST "+cronjobs+"/update", handler.AuthMiddleware(cronApi.Update))
		mux.HandleFunc("POST "+cronjobs+"/del", handler.AuthMiddleware(cronApi.Delete))
		mux.HandleFunc("POST "+cronjobs+"/status", handler.AuthMiddleware(cronApi.UpdateStatus))
		mux.HandleFunc("POST "+cronjobs+"/handle", handler.AuthMiddleware(cronApi.HandleOnce))
		mux.HandleFunc("POST "+cronjobs+"/stop", handler.AuthMiddleware(cronApi.Stop))
		mux.HandleFunc("POST "+cronjobs+"/next", handler.AuthMiddleware(cronApi.Next))
		mux.HandleFunc("POST "+cronjobs+"/search/records", handler.AuthMiddleware(cronApi.SearchRecords))
		mux.HandleFunc("POST "+cronjobs+"/records/log", handler.AuthMiddleware(cronApi.RecordLog))
		mux.HandleFunc("POST "+cronjobs+"/records/log/tail", handler.AuthMiddleware(cronApi.RecordLogTail))
		mux.HandleFunc("POST "+cronjobs+"/records/clear", handler.AuthMiddleware(cronApi.ClearRecords))
		mux.HandleFunc("POST "+cronjobs+"/export", handler.AuthMiddleware(cronApi.Export))
		// Native file download for the exported cronjob list.
		mux.HandleFunc("GET "+cronjobs+"/export/download", handler.AuthMiddleware(cronApi.ExportDownload))
		mux.HandleFunc("HEAD "+cronjobs+"/export/download", handler.AuthMiddleware(cronApi.ExportDownload))
		mux.HandleFunc("POST "+cronjobs+"/import", handler.AuthMiddleware(cronApi.Import))
		mux.HandleFunc("POST "+cronjobs+"/script/options", handler.AuthMiddleware(cronApi.ScriptOptions))

		mux.HandleFunc("POST /api/scripts/search", handler.AuthMiddleware(scriptApi.Search))
		mux.HandleFunc("POST /api/scripts/load/info", handler.AuthMiddleware(scriptApi.LoadInfo))
		mux.HandleFunc("POST /api/scripts/create", handler.AuthMiddleware(scriptApi.Create))
		mux.HandleFunc("POST /api/scripts/update", handler.AuthMiddleware(scriptApi.Update))
		mux.HandleFunc("POST /api/scripts/del", handler.AuthMiddleware(scriptApi.Delete))
		mux.HandleFunc("POST /api/scripts/run", handler.AuthMiddleware(scriptApi.Run))
		mux.HandleFunc("POST /api/scripts/run/stop", handler.AuthMiddleware(scriptApi.StopRun))
		mux.HandleFunc("POST /api/scripts/run/records", handler.AuthMiddleware(scriptApi.SearchRunRecords))
		mux.HandleFunc("POST /api/scripts/run/records/clear", handler.AuthMiddleware(scriptApi.ClearRunRecords))
		mux.HandleFunc("POST /api/scripts/run/log", handler.AuthMiddleware(scriptApi.RunLog))
		mux.HandleFunc("POST /api/scripts/versions", handler.AuthMiddleware(scriptApi.Versions))
		mux.HandleFunc("POST /api/scripts/versions/diff", handler.AuthMiddleware(scriptApi.DiffVersions))
		mux.HandleFunc("POST /api/scripts/versions/rollback", handler.AuthMiddleware(scriptApi.Rollback))

		mux.HandleFunc("POST /api/groups/search", handler.AuthMiddleware(groupApi.Search))
		mux.HandleFunc("POST /api/groups/create", handler.AuthMiddleware(groupApi.Create))
		mux.HandleFunc("POST /api/groups/update", handler.AuthMiddleware(groupApi.Update))
		mux.HandleFunc("POST /api/groups/del", handler.AuthMiddleware(groupApi.Delete))

		mux.HandleFunc("POST /api/filewatchs", handler.AuthMiddleware(watchApi.Create))
		mux.HandleFunc("POST /api/filewatchs/search", handler.AuthMiddleware(watchApi.Search))
		mux.HandleFunc("POST /api/filewatchs/stats", handler.AuthMiddleware(watchApi.Stats))
		mux.HandleFunc("POST /api/filewatchs/load/info", handler.AuthMiddleware(watchApi.LoadInfo))
		mux.HandleFunc("POST /api/filewatchs/update", handler.AuthMiddleware(watchApi.Update))
		mux.HandleFunc("POST /api/filewatchs/del", handler.AuthMiddleware(watchApi.Delete))
		mux.HandleFunc("POST /api/filewatchs/status", handler.AuthMiddleware(watchApi.UpdateStatus))
		mux.HandleFunc("POST /api/filewatchs/handle", handler.AuthMiddleware(watchApi.HandleOnce))
		mux.HandleFunc("POST /api/filewatchs/search/records", handler.AuthMiddleware(watchApi.SearchRecords))
		mux.HandleFunc("POST /api/filewatchs/records/log", handler.AuthMiddleware(watchApi.RecordLog))
		mux.HandleFunc("POST /api/filewatchs/records/log/tail", handler.AuthMiddleware(watchApi.RecordLogTail))
		mux.HandleFunc("POST /api/filewatchs/records/clear", handler.AuthMiddleware(watchApi.ClearRecords))
		mux.HandleFunc("POST /api/filewatchs/script/options", handler.AuthMiddleware(watchApi.ScriptOptions))

		mux.HandleFunc("POST /api/notify/bark/load", handler.AuthMiddleware(notifyApi.LoadConfig))
		mux.HandleFunc("POST /api/notify/bark/save", handler.AuthMiddleware(notifyApi.SaveConfig))
		mux.HandleFunc("POST /api/notify/bark/test", handler.AuthMiddleware(notifyApi.Test))
		mux.HandleFunc("POST /api/notify/channels/load", handler.AuthMiddleware(notifyApi.LoadChannels))
		mux.HandleFunc("POST /api/notify/channels/save", handler.AuthMiddleware(notifyApi.SaveChannels))
		mux.HandleFunc("POST /api/notify/channels/test", handler.AuthMiddleware(notifyApi.TestChannel))
		mux.HandleFunc("POST /api/notify/policy/load", handler.AuthMiddleware(notifyApi.LoadPolicy))
		mux.HandleFunc("POST /api/notify/policy/save", handler.AuthMiddleware(notifyApi.SavePolicy))

		mux.HandleFunc("POST /api/execution/search", handler.AuthMiddleware(executionApi.Search))
		mux.HandleFunc("POST /api/execution/stats", handler.AuthMiddleware(executionApi.Stats))
		mux.HandleFunc("POST /api/execution/running", handler.AuthMiddleware(executionApi.Running))
		mux.HandleFunc("POST /api/execution/logs/search", handler.AuthMiddleware(executionApi.SearchLogs))
		mux.HandleFunc("POST /api/execution/logs/export", handler.AuthMiddleware(executionApi.ExportLog))
		mux.HandleFunc("POST /api/execution/stop", handler.AuthMiddleware(executionApi.Stop))
		mux.HandleFunc("POST /api/execution/rerun", handler.AuthMiddleware(executionApi.Rerun))
	}

	web, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServerFS(web))
	return securityHeaders(mux)
}

// securityHeaders adds low-cost hardening headers to every response. The
// panel is a same-origin single-page app, so nosniff / DENY framing /
// same-origin referrer do not affect normal use.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
