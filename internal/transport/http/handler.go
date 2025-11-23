package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/domain"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/service"
)

type Handler struct {
	svc *service.PRService
}

func NewHandler(svc *service.PRService) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/team/add", h.CreateTeam)
	r.Get("/team/get", h.GetTeam)
	r.Post("/users/setIsActive", h.SetUserActive)
	r.Post("/pullRequest/create", h.CreatePR)
	r.Post("/pullRequest/merge", h.MergePR)
	r.Post("/pullRequest/reassign", h.ReassignReviewer)
	r.Get("/users/getReview", h.GetUserReviews)
	r.Get("/stats", h.GetStats)
	r.Post("/users/massDeactivate", h.MassDeactivate)
}

func (h *Handler) CreateTeam(w http.ResponseWriter, r *http.Request) {
	var req domain.Team
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	err := h.svc.CreateTeam(r.Context(), req)
	if errors.Is(err, service.ErrTeamExists) {
		renderJSON(w, r, http.StatusBadRequest, map[string]interface{}{
			"error": map[string]string{"code": "TEAM_EXISTS", "message": err.Error()},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusCreated, map[string]interface{}{"team": req})
}

func (h *Handler) GetTeam(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("team_name")
	if name == "" {
		renderError(w, r, http.StatusBadRequest, "team_name is required")
		return
	}

	team, err := h.svc.GetTeam(r.Context(), name)
	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "team not found"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusOK, team)
}

func (h *Handler) SetUserActive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID   string `json:"user_id"`
		IsActive bool   `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	u, err := h.svc.SetUserActive(r.Context(), req.UserID, req.IsActive)
	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "user not found"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusOK, map[string]interface{}{"user": u})
}

func (h *Handler) CreatePR(w http.ResponseWriter, r *http.Request) {
	var req domain.PullRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	pr, err := h.svc.CreatePR(r.Context(), req)
	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "author not found"},
		})
		return
	}
	if errors.Is(err, service.ErrPRExists) {
		renderJSON(w, r, http.StatusConflict, map[string]interface{}{
			"error": map[string]string{"code": "PR_EXISTS", "message": "pr already exists"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusCreated, map[string]interface{}{"pr": pr})
}

func (h *Handler) MergePR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PRID string `json:"pull_request_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	pr, err := h.svc.MergePR(r.Context(), req.PRID)
	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "pr not found"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusOK, map[string]interface{}{"pr": pr})
}

func (h *Handler) ReassignReviewer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PRID      string `json:"pull_request_id"`
		OldUserID string `json:"old_user_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	pr, newID, err := h.svc.ReassignReviewer(r.Context(), req.PRID, req.OldUserID)

	if errors.Is(err, service.ErrPRMerged) {
		renderJSON(w, r, http.StatusConflict, map[string]interface{}{
			"error": map[string]string{"code": "PR_MERGED", "message": err.Error()},
		})
		return
	}
	if errors.Is(err, service.ErrNotAssigned) {
		renderJSON(w, r, http.StatusConflict, map[string]interface{}{
			"error": map[string]string{"code": "NOT_ASSIGNED", "message": err.Error()},
		})
		return
	}
	if errors.Is(err, service.ErrNoCandidate) {
		renderJSON(w, r, http.StatusConflict, map[string]interface{}{
			"error": map[string]string{"code": "NO_CANDIDATE", "message": err.Error()},
		})
		return
	}

	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "resource not found"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusOK, map[string]interface{}{
		"pr":          pr,
		"replaced_by": newID,
	})
}

func (h *Handler) GetUserReviews(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		renderError(w, r, http.StatusBadRequest, "user_id is required")
		return
	}

	u, prs, err := h.svc.GetUserPRs(r.Context(), userID)
	if errors.Is(err, service.ErrNotFound) {
		renderJSON(w, r, http.StatusNotFound, map[string]interface{}{
			"error": map[string]string{"code": "NOT_FOUND", "message": "user not found"},
		})
		return
	}
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	if prs == nil {
		prs = []domain.PullRequest{}
	}

	renderJSON(w, r, http.StatusOK, map[string]interface{}{
		"user_id":       u.ID,
		"pull_requests": prs,
	})
}

func renderJSON(w http.ResponseWriter, r *http.Request, status int, v interface{}) {
	render.Status(r, status)
	render.JSON(w, r, v)
}

func renderError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	renderJSON(w, r, status, map[string]interface{}{
		"error": map[string]string{"message": msg},
	})
}

func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.GetStats(r.Context())
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	renderJSON(w, r, http.StatusOK, stats)
}

func (h *Handler) MassDeactivate(w http.ResponseWriter, r *http.Request) {
	var req domain.MassDeactivateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		renderError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.svc.MassDeactivate(r.Context(), req.UserIDs)
	if err != nil {
		renderError(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	renderJSON(w, r, http.StatusOK, resp)
}
