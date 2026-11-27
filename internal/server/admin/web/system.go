package web

import (
	"laz/internal/server/common/tasks"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) systemTasksHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, struct {
		Items []tasks.Task `json:"items"`
	}{Items: a.tasks.Snapshot()})
}

func (a *App) systemSummaryHandler(w http.ResponseWriter, r *http.Request) {
	name := a.appName
	if a.applicationSettings != nil {
		value, err := a.applicationSettings.Get()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		name = value.Name
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, a.systemInfo.Snapshot(r.Context(), name, a.timezoneLocation().String(), a.publicBaseURL))
}
