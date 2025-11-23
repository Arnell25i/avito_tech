package httpserver

import (
    "encoding/json"
    "net/http"

    "prreviewer/internal/models"
    "prreviewer/internal/storage"
)

type Handler struct {
    store *storage.Storage
}

func NewHandler(store *storage.Storage) http.Handler {
    h := &Handler{store: store}
    mux := http.NewServeMux()
    mux.HandleFunc("/team/add", h.handleTeamAdd)
    mux.HandleFunc("/team/get", h.handleTeamGet)
    mux.HandleFunc("/team/deactivate", h.handleTeamDeactivate)
    mux.HandleFunc("/users/setIsActive", h.handleSetIsActive)
    mux.HandleFunc("/pullRequest/create", h.handleCreatePR)
    mux.HandleFunc("/pullRequest/merge", h.handleMergePR)
    mux.HandleFunc("/pullRequest/reassign", h.handleReassign)
    mux.HandleFunc("/users/getReview", h.handleGetReview)
    mux.HandleFunc("/stats/assignments", h.handleStatsAssignments)
    mux.HandleFunc("/health", h.handleHealth)
    return mux
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }
    writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleTeamAdd(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var team models.Team
    if err := json.NewDecoder(r.Body).Decode(&team); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    created, derr := h.store.CreateTeam(team.TeamName, team.Members)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusCreated, map[string]any{"team": created})
}

func (h *Handler) handleTeamGet(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    teamName := r.URL.Query().Get("team_name")
    if teamName == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    team, derr := h.store.GetTeam(teamName)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, team)
}

func (h *Handler) handleTeamDeactivate(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var req struct {
        TeamName string `json:"team_name"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }
    if req.TeamName == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    res, derr := h.store.BulkDeactivateTeam(req.TeamName)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleSetIsActive(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var req struct {
        UserID   string `json:"user_id"`
        IsActive bool   `json:"is_active"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }
    if req.UserID == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    user, derr := h.store.SetUserActive(req.UserID, req.IsActive)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handler) handleCreatePR(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var req struct {
        ID       string `json:"pull_request_id"`
        Name     string `json:"pull_request_name"`
        AuthorID string `json:"author_id"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }
    if req.ID == "" || req.Name == "" || req.AuthorID == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    pr, derr := h.store.CreatePullRequest(req.ID, req.Name, req.AuthorID)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusCreated, map[string]any{"pr": pr})
}

func (h *Handler) handleMergePR(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var req struct {
        ID string `json:"pull_request_id"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }
    if req.ID == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    pr, derr := h.store.MergePullRequest(req.ID)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, map[string]any{"pr": pr})
}

func (h *Handler) handleReassign(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    var req struct {
        PullRequestID string `json:"pull_request_id"`
        OldUserID     string `json:"old_user_id"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        w.WriteHeader(http.StatusBadRequest)
        return
    }
    if req.PullRequestID == "" || req.OldUserID == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    pr, replacedBy, derr := h.store.ReassignReviewer(req.PullRequestID, req.OldUserID)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, map[string]any{
        "pr":          pr,
        "replaced_by": replacedBy,
    })
}

func (h *Handler) handleGetReview(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    userID := r.URL.Query().Get("user_id")
    if userID == "" {
        w.WriteHeader(http.StatusBadRequest)
        return
    }

    uid, prs, derr := h.store.GetUserReviews(userID)
    if derr != nil {
        writeDomainError(w, derr)
        return
    }

    writeJSON(w, http.StatusOK, map[string]any{
        "user_id":       uid,
        "pull_requests": prs,
    })
}

func (h *Handler) handleStatsAssignments(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }

    stats := h.store.StatsAssignments()
    writeJSON(w, http.StatusOK, map[string]any{
        "by_user": stats,
    })
}

func writeDomainError(w http.ResponseWriter, derr *models.DomainError) {
    status := derr.Status
    if status == 0 {
        status = http.StatusInternalServerError
    }
    resp := models.ErrorResponse{
        Error: models.Error{
            Code:    derr.Code,
            Message: derr.Message,
        },
    }
    writeJSON(w, status, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    _ = json.NewEncoder(w).Encode(v)
}
