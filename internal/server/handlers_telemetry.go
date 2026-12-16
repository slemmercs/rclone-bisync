package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func streamRedactedLog(w http.ResponseWriter, rootPath, filename, downloadFilename, missingError string) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		writeJSON(w, http.StatusOK, models.ErrorResponse{Status: "error", Error: missingError})
		return
	}
	defer root.Close()

	file, err := root.Open(filename)
	if err != nil {
		writeJSON(w, http.StatusOK, models.ErrorResponse{Status: "error", Error: missingError})
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", downloadFilename))

	scanner := bufio.NewScanner(file)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	flusher, _ := w.(http.Flusher)
	lines := 0
	for scanner.Scan() {
		masked := logger.MaskLine(scanner.Text())
		_, _ = w.Write([]byte(masked + "\n"))
		lines++
		if flusher != nil && lines%50 == 0 {
			flusher.Flush()
		}
	}
	if flusher != nil {
		flusher.Flush()
	}
}

func (s *Server) handleDaemonHealth(w http.ResponseWriter, r *http.Request) {
	if s.TelemetryService == nil {
		writeJSON(w, http.StatusOK, models.DaemonHealthResponse{
			Status: "offline",
		})
		return
	}
	health := s.TelemetryService.GetDaemonHealth(r.Context())
	statusStr, _ := health["status"].(string)
	latency, _ := health["response_time_ms"].(float64)
	lastCheck, _ := health["last_check"].(float64)
	writeJSON(w, http.StatusOK, models.DaemonHealthResponse{
		Status:         statusStr,
		ResponseTimeMs: latency,
		LastCheck:      lastCheck,
	})
}

func (s *Server) handleMCPStatus(w http.ResponseWriter, _ *http.Request) {
	if s.TelemetryService == nil {
		writeJSON(w, http.StatusOK, models.MCPStatus{Status: "offline"})
		return
	}
	writeJSON(w, http.StatusOK, s.TelemetryService.GetMCPStatus())
}

func (s *Server) handleRawBisyncLog(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	if cfg == nil || cfg.LogFile == "" {
		writeJSON(w, http.StatusOK, models.ErrorResponse{Status: "error", Error: "Log file not found"})
		return
	}
	dir := filepath.Dir(cfg.LogFile)
	base := filepath.Base(cfg.LogFile)
	streamRedactedLog(w, dir, base, "bisync.log", "Log file not found")
}

func (s *Server) handleRawDaemonLog(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	if cfg == nil || cfg.BaseDir == "" {
		writeJSON(w, http.StatusOK, models.ErrorResponse{Status: "error", Error: "Daemon log file not found"})
		return
	}
	streamRedactedLog(w, cfg.BaseDir, "rclone-daemon.log", "rclone-daemon.log", "Daemon log file not found")
}

func (s *Server) handleDaemonLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runID := strings.TrimSpace(q.Get("run_id"))
	jobIDStr := q.Get("job_id")
	jobID := 0
	if jobIDStr != "" {
		if parsed, err := strconv.Atoi(jobIDStr); err == nil {
			jobID = parsed
		}
	}

	startStr := q.Get("start_time")
	if startStr == "" {
		startStr = q.Get("start")
	}
	endStr := q.Get("end_time")
	if endStr == "" {
		endStr = q.Get("end")
	}

	var startTime, endTime time.Time
	if startStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, startStr); err == nil {
			startTime = t
		} else if t, err := time.Parse(time.RFC3339, startStr); err == nil {
			startTime = t
		}
	}
	if endStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, endStr); err == nil {
			endTime = t
		} else if t, err := time.Parse(time.RFC3339, endStr); err == nil {
			endTime = t
		}
	}

	limit := 200
	if qLimit := q.Get("limit"); qLimit != "" {
		if parsed, err := strconv.Atoi(qLimit); err == nil && parsed > 0 {
			if parsed > 1000 {
				parsed = 1000
			}
			limit = parsed
		}
	}

	// 1. Deduplication runs: query bisync.log directly for run_id
	if runID != "" && strings.HasPrefix(runID, "dedupe-") {
		if s.LogService != nil {
			logs, err := s.LogService.FilterLogsByRunID(s.Config.LogFile, runID, limit)
			if err != nil {
				writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
					RunID: runID,
					JobID: jobID,
					Logs:  []string{},
					Error: err.Error(),
				})
				return
			}
			if logs == nil {
				logs = []string{}
			}
			writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
				RunID:      runID,
				JobID:      jobID,
				Count:      len(logs),
				Logs:       logs,
				Correlated: true,
			})
			return
		}
	}

	// 2. Correlated sync run without explicit timestamps: resolve window from bisync.log
	if runID != "" && startTime.IsZero() && s.LogService != nil {
		if st, et, found := s.LogService.GetRunTimeWindow(s.Config.LogFile, runID); found {
			startTime = st
			endTime = et
		}
	}

	// 3. If a specific run_id was requested but no time window could be resolved:
	// do NOT fall back to unfiltered tail of all previous daemon runs.
	if runID != "" && startTime.IsZero() && s.LogService != nil {
		directLogs, _ := s.LogService.FilterLogsByRunID(s.Config.LogFile, runID, limit)
		if directLogs == nil {
			directLogs = []string{}
		}
		writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
			RunID:      runID,
			JobID:      jobID,
			Count:      len(directLogs),
			Logs:       directLogs,
			Correlated: true,
		})
		return
	}

	if s.LogService == nil {
		writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
			RunID: runID,
			JobID: jobID,
			Logs:  []string{},
			Error: "LogService not initialized",
		})
		return
	}

	daemonLog := filepath.Join(s.Config.BaseDir, "rclone-daemon.log")
	if _, err := os.Stat(daemonLog); os.IsNotExist(err) {
		writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
			RunID:      runID,
			JobID:      jobID,
			Count:      0,
			Logs:       []string{},
			Correlated: !startTime.IsZero(),
		})
		return
	}

	logs, err := s.LogService.FilterDaemonLogs(daemonLog, startTime, endTime, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
			RunID: runID,
			JobID: jobID,
			Logs:  []string{},
			Error: err.Error(),
		})
		return
	}

	if logs == nil {
		logs = []string{}
	}

	writeJSON(w, http.StatusOK, models.DaemonLogsResponse{
		RunID:      runID,
		JobID:      jobID,
		Count:      len(logs),
		Logs:       logs,
		Correlated: !startTime.IsZero(),
	})
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	if s.TelemetryService == nil {
		writeJSON(w, http.StatusOK, models.TelemetryResponse{})
		return
	}
	limit := 40
	if qLimit := r.URL.Query().Get("limit"); qLimit != "" {
		if parsed, err := strconv.Atoi(qLimit); err == nil && parsed > 0 {
			if parsed > 500 {
				parsed = 500
			}
			limit = parsed
		}
	}
	isSyncing := false
	if s.SyncService != nil {
		isSyncing = s.SyncService.IsSyncing()
	}
	if !isSyncing && s.ProfileService != nil {
		isSyncing = s.ProfileService.IsAnySyncing()
	}
	rawPayload := s.TelemetryService.GetTelemetryPayload(r.Context(), isSyncing, limit)
	var resp models.TelemetryResponse
	if data, err := json.Marshal(rawPayload); err == nil {
		_ = json.Unmarshal(data, &resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleBisyncLogs(w http.ResponseWriter, r *http.Request) {
	page := 1
	limit := 50
	q := r.URL.Query()
	if pStr := q.Get("page"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			page = p
		}
	}
	if lStr := q.Get("limit"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
			if l > 500 {
				l = 500
			}
			limit = l
		}
	}

	var filter services.LogFilter
	if exStr := q.Get("exclude_types"); exStr != "" {
		for _, part := range strings.Split(exStr, ",") {
			if t := strings.TrimSpace(strings.ToLower(part)); t != "" {
				filter.ExcludeTypes = append(filter.ExcludeTypes, t)
			}
		}
	}
	for _, part := range q["exclude_type"] {
		if t := strings.TrimSpace(strings.ToLower(part)); t != "" {
			filter.ExcludeTypes = append(filter.ExcludeTypes, t)
		}
	}
	if tStr := q.Get("type"); tStr != "" {
		for _, part := range strings.Split(tStr, ",") {
			if t := strings.TrimSpace(strings.ToLower(part)); t != "" {
				filter.Types = append(filter.Types, t)
			}
		}
	}
	if lvlStr := q.Get("level"); lvlStr != "" {
		for _, part := range strings.Split(lvlStr, ",") {
			if l := strings.TrimSpace(strings.ToLower(part)); l != "" {
				filter.Levels = append(filter.Levels, l)
			}
		}
	}

	logFile := ""
	if s.Config != nil {
		logFile = s.Config.LogFile
	}

	res := services.TailJSONLogPaginatedFiltered(logFile, page, limit, filter)
	writeJSON(w, http.StatusOK, res)
}
