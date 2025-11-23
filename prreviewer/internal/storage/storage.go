package storage

import (
	"context"
	"database/sql"
	"math/rand"
	"net/http"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"prreviewer/internal/models"
)

type Storage struct {
	db  *sql.DB
	rnd *rand.Rand
}

func NewStorage(dsn string) (*Storage, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	s := &Storage{
		db:  db,
		rnd: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
	if err := s.initSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}


func (s *Storage) initSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS teams (
			team_name TEXT PRIMARY KEY
		);`,
		`CREATE TABLE IF NOT EXISTS users (
			user_id TEXT PRIMARY KEY,
			username TEXT NOT NULL,
			team_name TEXT,
			is_active BOOLEAN NOT NULL DEFAULT TRUE
		);`,
		`CREATE TABLE IF NOT EXISTS pull_requests (
			pr_id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			author_id TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL,
			merged_at TIMESTAMP NULL
		);`,
		`CREATE TABLE IF NOT EXISTS pull_request_reviewers (
			pr_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			PRIMARY KEY (pr_id, user_id)
		);`,
	}

	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Storage) CreateTeam(teamName string, members []models.TeamMember) (*models.Team, *models.DomainError) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, internalError(err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM teams WHERE team_name = $1)`, teamName).Scan(&exists); err != nil {
		return nil, internalError(err)
	}
	if exists {
		return nil, &models.DomainError{
			Status:  http.StatusBadRequest,
			Code:    models.ErrorCodeTeamExists,
			Message: "team_name already exists",
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO teams (team_name) VALUES ($1)`, teamName); err != nil {
		return nil, internalError(err)
	}

	for _, m := range members {
		if m.UserID == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO users (user_id, username, team_name, is_active)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id) DO UPDATE
			SET username = EXCLUDED.username,
				team_name = EXCLUDED.team_name,
				is_active = EXCLUDED.is_active
		`, m.UserID, m.Username, teamName, m.IsActive); err != nil {
			return nil, internalError(err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, internalError(err)
	}
	return s.GetTeam(teamName)
}

func (s *Storage) GetTeam(teamName string) (*models.Team, *models.DomainError) {
	ctx := context.Background()

	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM teams WHERE team_name = $1)`, teamName).Scan(&exists); err != nil {
		return nil, internalError(err)
	}
	if !exists {
		return nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "team not found",
		}
	}

	rows, err := s.db.QueryContext(ctx, `SELECT user_id, username, is_active FROM users WHERE team_name = $1`, teamName)
	if err != nil {
		return nil, internalError(err)
	}
	defer rows.Close()

	members := make([]models.TeamMember, 0)
	for rows.Next() {
		var m models.TeamMember
		if err := rows.Scan(&m.UserID, &m.Username, &m.IsActive); err != nil {
			return nil, internalError(err)
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, internalError(err)
	}

	return &models.Team{
		TeamName: teamName,
		Members:  members,
	}, nil
}

func (s *Storage) SetUserActive(userID string, active bool) (*models.User, *models.DomainError) {
	ctx := context.Background()
	res, err := s.db.ExecContext(ctx, `UPDATE users SET is_active = $1 WHERE user_id = $2`, active, userID)
	if err != nil {
		return nil, internalError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, internalError(err)
	}
	if n == 0 {
		return nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "user not found",
		}
	}
	return s.GetUser(userID)
}

func (s *Storage) GetUser(userID string) (*models.User, *models.DomainError) {
	ctx := context.Background()
	row := s.db.QueryRowContext(ctx, `SELECT user_id, username, team_name, is_active FROM users WHERE user_id = $1`, userID)
	var u models.User
	if err := row.Scan(&u.UserID, &u.Username, &u.TeamName, &u.IsActive); err != nil {
		if err == sql.ErrNoRows {
			return nil, &models.DomainError{
				Status:  http.StatusNotFound,
				Code:    models.ErrorCodeNotFound,
				Message: "user not found",
			}
		}
		return nil, internalError(err)
	}
	return &u, nil
}

func (s *Storage) CreatePullRequest(prID, name, authorID string) (*models.PullRequest, *models.DomainError) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, internalError(err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pull_requests WHERE pr_id = $1)`, prID).Scan(&exists); err != nil {
		return nil, internalError(err)
	}
	if exists {
		return nil, &models.DomainError{
			Status:  http.StatusConflict,
			Code:    models.ErrorCodePRExists,
			Message: "PR id already exists",
		}
	}

	author, derr := s.getUserTx(ctx, tx, authorID)
	if derr != nil {
		return nil, derr
	}
	if author.TeamName == "" {
		return nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "author team not found",
		}
	}

	var teamExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM teams WHERE team_name = $1)`, author.TeamName).Scan(&teamExists); err != nil {
		return nil, internalError(err)
	}
	if !teamExists {
		return nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "author team not found",
		}
	}

	candRows, err := tx.QueryContext(ctx, `
		SELECT user_id
		FROM users
		WHERE team_name = $1 AND is_active = TRUE AND user_id <> $2
	`, author.TeamName, authorID)
	if err != nil {
		return nil, internalError(err)
	}
	defer candRows.Close()

	candidates := make([]string, 0)
	for candRows.Next() {
		var id string
		if err := candRows.Scan(&id); err != nil {
			return nil, internalError(err)
		}
		candidates = append(candidates, id)
	}
	if err := candRows.Err(); err != nil {
		return nil, internalError(err)
	}

	assigned := make([]string, 0)
	if len(candidates) > 0 {
		s.rnd.Shuffle(len(candidates), func(i, j int) {
			candidates[i], candidates[j] = candidates[j], candidates[i]
		})
		limit := 2
		if len(candidates) < limit {
			limit = len(candidates)
		}
		for i := 0; i < limit; i++ {
			assigned = append(assigned, candidates[i])
		}
	}

	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pull_requests (pr_id, name, author_id, status, created_at, merged_at)
		VALUES ($1, $2, $3, $4, $5, NULL)
	`, prID, name, authorID, "OPEN", now); err != nil {
		return nil, internalError(err)
	}

	for _, rid := range assigned {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO pull_request_reviewers (pr_id, user_id)
			VALUES ($1, $2)
		`, prID, rid); err != nil {
			return nil, internalError(err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, internalError(err)
	}

	pr := &models.PullRequest{
		ID:                prID,
		Name:              name,
		AuthorID:          authorID,
		Status:            "OPEN",
		AssignedReviewers: assigned,
		CreatedAt:         now,
		MergedAt:          nil,
	}
	return pr, nil
}

func (s *Storage) GetPullRequest(prID string) (*models.PullRequest, *models.DomainError) {
	ctx := context.Background()
	row := s.db.QueryRowContext(ctx, `
		SELECT pr_id, name, author_id, status, created_at, merged_at
		FROM pull_requests
		WHERE pr_id = $1
	`, prID)

	var pr models.PullRequest
	var mergedAt sql.NullTime
	if err := row.Scan(&pr.ID, &pr.Name, &pr.AuthorID, &pr.Status, &pr.CreatedAt, &mergedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, &models.DomainError{
				Status:  http.StatusNotFound,
				Code:    models.ErrorCodeNotFound,
				Message: "pull request not found",
			}
		}
		return nil, internalError(err)
	}
	if mergedAt.Valid {
		t := mergedAt.Time
		pr.MergedAt = &t
	}

	rrows, err := s.db.QueryContext(ctx, `
		SELECT user_id FROM pull_request_reviewers WHERE pr_id = $1
	`, prID)
	if err != nil {
		return nil, internalError(err)
	}
	defer rrows.Close()
	pr.AssignedReviewers = make([]string, 0)
	for rrows.Next() {
		var id string
		if err := rrows.Scan(&id); err != nil {
			return nil, internalError(err)
		}
		pr.AssignedReviewers = append(pr.AssignedReviewers, id)
	}
	if err := rrows.Err(); err != nil {
		return nil, internalError(err)
	}

	return &pr, nil
}

func (s *Storage) MergePullRequest(prID string) (*models.PullRequest, *models.DomainError) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, internalError(err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `
		SELECT pr_id, name, author_id, status, created_at, merged_at
		FROM pull_requests
		WHERE pr_id = $1
	`, prID)

	var pr models.PullRequest
	var mergedAt sql.NullTime
	if err := row.Scan(&pr.ID, &pr.Name, &pr.AuthorID, &pr.Status, &pr.CreatedAt, &mergedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, &models.DomainError{
				Status:  http.StatusNotFound,
				Code:    models.ErrorCodeNotFound,
				Message: "pull request not found",
			}
		}
		return nil, internalError(err)
	}

	if pr.Status != "MERGED" {
		now := time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `
			UPDATE pull_requests
			SET status = $1, merged_at = $2
			WHERE pr_id = $3
		`, "MERGED", now, prID); err != nil {
			return nil, internalError(err)
		}
		pr.Status = "MERGED"
		pr.MergedAt = &now
	} else if mergedAt.Valid {
		t := mergedAt.Time
		pr.MergedAt = &t
	}

	rrows, err := tx.QueryContext(ctx, `
		SELECT user_id FROM pull_request_reviewers WHERE pr_id = $1
	`, prID)
	if err != nil {
		return nil, internalError(err)
	}
	defer rrows.Close()
	pr.AssignedReviewers = make([]string, 0)
	for rrows.Next() {
		var id string
		if err := rrows.Scan(&id); err != nil {
			return nil, internalError(err)
		}
		pr.AssignedReviewers = append(pr.AssignedReviewers, id)
	}
	if err := rrows.Err(); err != nil {
		return nil, internalError(err)
	}

	if err := tx.Commit(); err != nil {
		return nil, internalError(err)
	}
	return &pr, nil
}

func (s *Storage) ReassignReviewer(prID, oldUserID string) (*models.PullRequest, string, *models.DomainError) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", internalError(err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `
		SELECT pr_id, name, author_id, status, created_at, merged_at
		FROM pull_requests
		WHERE pr_id = $1
	`, prID)

	var pr models.PullRequest
	var mergedAt sql.NullTime
	if err := row.Scan(&pr.ID, &pr.Name, &pr.AuthorID, &pr.Status, &pr.CreatedAt, &mergedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, "", &models.DomainError{
				Status:  http.StatusNotFound,
				Code:    models.ErrorCodeNotFound,
				Message: "pull request not found",
			}
		}
		return nil, "", internalError(err)
	}
	if mergedAt.Valid {
		t := mergedAt.Time
		pr.MergedAt = &t
	}

	if pr.Status == "MERGED" {
		return nil, "", &models.DomainError{
			Status:  http.StatusConflict,
			Code:    models.ErrorCodePRMerged,
			Message: "cannot reassign on merged PR",
		}
	}

	rrows, err := tx.QueryContext(ctx, `
		SELECT user_id FROM pull_request_reviewers WHERE pr_id = $1
	`, prID)
	if err != nil {
		return nil, "", internalError(err)
	}
	defer rrows.Close()
	assigned := make([]string, 0)
	for rrows.Next() {
		var id string
		if err := rrows.Scan(&id); err != nil {
			return nil, "", internalError(err)
		}
		assigned = append(assigned, id)
	}
	if err := rrows.Err(); err != nil {
		return nil, "", internalError(err)
	}

	foundIdx := -1
	for i, id := range assigned {
		if id == oldUserID {
			foundIdx = i
			break
		}
	}
	if foundIdx == -1 {
		return nil, "", &models.DomainError{
			Status:  http.StatusConflict,
			Code:    models.ErrorCodeNotAssigned,
			Message: "reviewer is not assigned to this PR",
		}
	}

	oldUser, derr := s.getUserTx(ctx, tx, oldUserID)
	if derr != nil {
		return nil, "", derr
	}

	teamName := oldUser.TeamName
	if teamName == "" {
		return nil, "", &models.DomainError{
			Status:  http.StatusConflict,
			Code:    models.ErrorCodeNoCandidate,
			Message: "no active replacement candidate in team",
		}
	}

	candRows, err := tx.QueryContext(ctx, `
		SELECT user_id
		FROM users
		WHERE team_name = $1 AND is_active = TRUE
	`, teamName)
	if err != nil {
		return nil, "", internalError(err)
	}
	defer candRows.Close()

	assignedSet := make(map[string]struct{}, len(assigned))
	for _, id := range assigned {
		assignedSet[id] = struct{}{}
	}

	candidates := make([]string, 0)
	for candRows.Next() {
		var id string
		if err := candRows.Scan(&id); err != nil {
			return nil, "", internalError(err)
		}
		if id == pr.AuthorID {
			continue
		}
		if _, exists := assignedSet[id]; exists {
			continue
		}
		candidates = append(candidates, id)
	}
	if err := candRows.Err(); err != nil {
		return nil, "", internalError(err)
	}

	if len(candidates) == 0 {
		return nil, "", &models.DomainError{
			Status:  http.StatusConflict,
			Code:    models.ErrorCodeNoCandidate,
			Message: "no active replacement candidate in team",
		}
	}

	s.rnd.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	newUserID := candidates[0]

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM pull_request_reviewers
		WHERE pr_id = $1 AND user_id = $2
	`, prID, oldUserID); err != nil {
		return nil, "", internalError(err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pull_request_reviewers (pr_id, user_id)
		VALUES ($1, $2)
	`, prID, newUserID); err != nil {
		return nil, "", internalError(err)
	}

	for i, id := range assigned {
		if id == oldUserID {
			assigned[i] = newUserID
			break
		}
	}
	pr.AssignedReviewers = assigned

	if err := tx.Commit(); err != nil {
		return nil, "", internalError(err)
	}

	return &pr, newUserID, nil
}

func (s *Storage) GetUserReviews(userID string) (string, []models.PullRequestShort, *models.DomainError) {
	ctx := context.Background()

	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE user_id = $1)`, userID).Scan(&exists); err != nil {
		return "", nil, internalError(err)
	}
	if !exists {
		return "", nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "user not found",
		}
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT pr.pr_id, pr.name, pr.author_id, pr.status
		FROM pull_requests pr
		JOIN pull_request_reviewers r ON r.pr_id = pr.pr_id
		WHERE r.user_id = $1
	`, userID)
	if err != nil {
		return "", nil, internalError(err)
	}
	defer rows.Close()

	result := make([]models.PullRequestShort, 0)
	for rows.Next() {
		var srt models.PullRequestShort
		if err := rows.Scan(&srt.ID, &srt.Name, &srt.AuthorID, &srt.Status); err != nil {
			return "", nil, internalError(err)
		}
		result = append(result, srt)
	}
	if err := rows.Err(); err != nil {
		return "", nil, internalError(err)
	}

	return userID, result, nil
}

func (s *Storage) BulkDeactivateTeam(teamName string) (*models.BulkDeactivateResult, *models.DomainError) {
	ctx := context.Background()

	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM teams WHERE team_name = $1)`, teamName).Scan(&exists); err != nil {
		return nil, internalError(err)
	}
	if !exists {
		return nil, &models.DomainError{
			Status:  http.StatusNotFound,
			Code:    models.ErrorCodeNotFound,
			Message: "team not found",
		}
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE users
		SET is_active = FALSE
		WHERE team_name = $1 AND is_active = TRUE
	`, teamName)
	if err != nil {
		return nil, internalError(err)
	}
	deactivated, err := res.RowsAffected()
	if err != nil {
		return nil, internalError(err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT pr.pr_id, r.user_id
		FROM pull_requests pr
		JOIN pull_request_reviewers r ON r.pr_id = pr.pr_id
		JOIN users u ON u.user_id = r.user_id
		WHERE pr.status = 'OPEN' AND u.team_name = $1 AND u.is_active = FALSE
	`, teamName)
	if err != nil {
		return nil, internalError(err)
	}
	defer rows.Close()

	type pair struct {
		prID string
		uid  string
	}
	targets := make([]pair, 0)
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.prID, &p.uid); err != nil {
			return nil, internalError(err)
		}
		targets = append(targets, p)
	}
	if err := rows.Err(); err != nil {
		return nil, internalError(err)
	}

	reassigned := 0
	removed := 0

	for _, t := range targets {
		_, _, derr := s.ReassignReviewer(t.prID, t.uid)
		if derr == nil {
			reassigned++
			continue
		}
		if derr.Code == models.ErrorCodeNoCandidate {
			if _, err := s.db.ExecContext(ctx, `
				DELETE FROM pull_request_reviewers
				WHERE pr_id = $1 AND user_id = $2
			`, t.prID, t.uid); err != nil {
				return nil, internalError(err)
			}
			removed++
		}
	}

	resStruct := &models.BulkDeactivateResult{
		TeamName:         teamName,
		DeactivatedUsers: int(deactivated),
		Reassigned:       reassigned,
		Removed:          removed,
	}
	return resStruct, nil
}

func (s *Storage) StatsAssignments() []models.AssignmentStat {
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id, COUNT(*) AS cnt
		FROM pull_request_reviewers
		GROUP BY user_id
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	stats := make([]models.AssignmentStat, 0)
	for rows.Next() {
		var stat models.AssignmentStat
		if err := rows.Scan(&stat.UserID, &stat.Assignments); err != nil {
			return nil
		}
		stats = append(stats, stat)
	}
	return stats
}

func (s *Storage) getUserTx(ctx context.Context, tx *sql.Tx, userID string) (*models.User, *models.DomainError) {
	row := tx.QueryRowContext(ctx, `SELECT user_id, username, team_name, is_active FROM users WHERE user_id = $1`, userID)
	var u models.User
	if err := row.Scan(&u.UserID, &u.Username, &u.TeamName, &u.IsActive); err != nil {
		if err == sql.ErrNoRows {
			return nil, &models.DomainError{
				Status:  http.StatusNotFound,
				Code:    models.ErrorCodeNotFound,
				Message: "user not found",
			}
		}
		return nil, internalError(err)
	}
	return &u, nil
}

func internalError(err error) *models.DomainError {
	return &models.DomainError{
		Status:  http.StatusInternalServerError,
		Code:    "",
		Message: "internal error",
	}
}
