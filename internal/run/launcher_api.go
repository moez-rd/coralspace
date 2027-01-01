package run

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

const (
	longestPoll = 30 * time.Second
	mostReport  = 8 << 20
)

// What a launcher asks for work with.
type Wanted struct {
	// What the runs that it has leave of its memory. It gets only a run that fits.
	FreeMemoryMiB int32 `json:"free_memory_mib"`
	// The runs that it is stopping already.
	Cancelling []int64 `json:"cancelling"`
}

type Started struct {
	ContainerID string `json:"container_id"`
	ImageID     string `json:"image_id"`
}

// For launchers only: it hands out the secrets of runs. Each launcher names itself in the path, and holds the runs that
// it claimed.
func (r *Runs) LauncherAPI(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /launchers/{launcher}/work", r.giveWork)
	onRun(mux, "lease", func(ctx context.Context, launcher string, id int64, _ struct{}) error {
		return r.renew(ctx, launcher, id)
	})
	onRun(mux, "started", func(ctx context.Context, launcher string, id int64, report Started) error {
		slog.InfoContext(ctx, "run started", "run", id, "launcher", launcher, "container", report.ContainerID, "image", report.ImageID)
		return r.started(ctx, launcher, id, report.ImageID)
	})
	onRun(mux, "output", r.write)
	onRun(mux, "finished", r.finish)

	// Hashed, so that the time of the comparison does not tell how long the token is.
	wanted := sha256.Sum256([]byte("Bearer " + token))
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		given := sha256.Sum256([]byte(req.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(given[:], wanted[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuse(w, http.StatusUnauthorized, "send the launcher's token as a bearer token")
			return
		}
		mux.ServeHTTP(w, req)
	})
}

// Answers with a run or with cancels, and with 204 once it has waited as long as it does or the launcher must ask again.
func (r *Runs) giveWork(w http.ResponseWriter, req *http.Request) {
	var wanted Wanted
	if !readReport(w, req, &wanted) {
		return
	}
	work, err := r.work(req.Context(), req.PathValue("launcher"), wanted.FreeMemoryMiB, wanted.Cancelling, longestPoll)
	switch {
	case err != nil:
		refuseError(w, req, err)
	case work.Run == nil && len(work.Cancel) == 0:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(work)
	}
}

func onRun[Report any](mux *http.ServeMux, what string, take func(context.Context, string, int64, Report) error) {
	mux.HandleFunc("POST /launchers/{launcher}/runs/{run}/"+what, func(w http.ResponseWriter, req *http.Request) {
		var report Report
		id, err := strconv.ParseInt(req.PathValue("run"), 10, 64)
		if err != nil {
			refuseError(w, req, errNotHeld)
			return
		}
		if !readReport(w, req, &report) {
			return
		}
		if err := take(req.Context(), req.PathValue("launcher"), id, report); err != nil {
			refuseError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func readReport(w http.ResponseWriter, req *http.Request, into any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, req.Body, mostReport)).Decode(into)
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		refuse(w, http.StatusRequestEntityTooLarge, "a report has at most 8 MiB")
		return false
	}
	if err != nil {
		refuse(w, http.StatusBadRequest, "the body cannot be read: "+err.Error())
		return false
	}
	return true
}

func refuseError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, errNotHeld):
		refuse(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errNoEvent), errors.Is(err, errNoEnding):
		refuse(w, http.StatusBadRequest, err.Error())
	case req.Context().Err() != nil:
		// The launcher is gone.
	default:
		slog.ErrorContext(req.Context(), "request of a launcher failed", "path", req.URL.Path, "error", err)
		refuse(w, http.StatusInternalServerError, "the request failed; the log of serve says why")
	}
}

func refuse(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": reason})
}
