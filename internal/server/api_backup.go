package server

import (
	"fmt"
	"net/http"
	"time"

	"github.com/bangzi-dev/bangzi/internal/backup"
)

// maxRestoreBytes bounds an uploaded archive before it is even unpacked.
const maxRestoreBytes = 512 << 20

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if s.deps.ApplyRestore == nil {
		writeError(w, http.StatusNotImplemented, "backup is not available in this build")
		return
	}
	filename := fmt.Sprintf("bangzi-backup-%s.tar.gz", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)

	// Headers are already on the wire by the time an error can surface, so a
	// failure here can only be logged.
	if err := backup.Create(r.Context(), s.deps.Store.DB(), s.deps.Config.DataDir, s.deps.Version, w); err != nil {
		s.deps.Logger.Error("create backup", "error", err)
	}
}

// handleRestore hands the archive to the host, which validates it, swaps the
// data directory and restarts the process. The response is sent before the
// swap, so the caller learns whether the archive was acceptable.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if s.deps.ApplyRestore == nil {
		writeError(w, http.StatusNotImplemented, "restore is not available in this build")
		return
	}

	body := http.MaxBytesReader(w, r.Body, maxRestoreBytes)
	if err := s.deps.ApplyRestore(r.Context(), body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"restartRequired": true,
		"message":         "the archive was accepted; the server is restarting to apply it",
	})
}
