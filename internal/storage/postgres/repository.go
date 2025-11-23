package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/domain"
)

// пул соединений (pgxpool для многопоточки)
type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// создаем команду и всех ее участников
func (r *Repository) CreateTeam(ctx context.Context, team domain.Team) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var teamID int
	err = tx.QueryRow(ctx, `
        INSERT INTO teams (name) VALUES ($1) 
        ON CONFLICT (name) DO NOTHING 
        RETURNING id`, team.Name).Scan(&teamID)

	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("team already exists")
	}
	if err != nil {
		return fmt.Errorf("failed to insert team: %w", err)
	}

	for _, user := range team.Members {
		_, err := tx.Exec(ctx, `
            INSERT INTO users (id, username, is_active, team_id)
            VALUES ($1, $2, $3, $4)
            ON CONFLICT (id) DO UPDATE 
            SET username = EXCLUDED.username, is_active = EXCLUDED.is_active, team_id = EXCLUDED.team_id`,
			user.ID, user.Username, user.IsActive, teamID)
		if err != nil {
			return fmt.Errorf("failed to upsert user %s: %w", user.ID, err)
		}
	}

	return tx.Commit(ctx)
}

// ищем кого можно назначить ревюером
func (r *Repository) GetTeamByName(ctx context.Context, name string) (*domain.Team, error) {
	team := &domain.Team{Name: name}
	var teamID int

	err := r.pool.QueryRow(ctx, "SELECT id FROM teams WHERE name = $1", name).Scan(&teamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	team.ID = teamID

	rows, err := r.pool.Query(ctx, "SELECT id, username, is_active FROM users WHERE team_id = $1", teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Username, &u.IsActive); err != nil {
			return nil, err
		}
		u.TeamID = teamID
		team.Members = append(team.Members, u)
	}

	return team, nil
}

// меняет флаг is_active у пользователя
func (r *Repository) SetUserActive(ctx context.Context, userID string, isActive bool) (bool, error) {
	tag, err := r.pool.Exec(ctx, "UPDATE users SET is_active = $1 WHERE id = $2", isActive, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// извлечение инфы о пользователе
func (r *Repository) GetUser(ctx context.Context, userID string) (*domain.User, error) {
	u := &domain.User{}
	var teamName string
	err := r.pool.QueryRow(ctx, `
        SELECT u.id, u.username, u.is_active, u.team_id, t.name 
        FROM users u
        JOIN teams t ON u.team_id = t.id
        WHERE u.id = $1`, userID).Scan(&u.ID, &u.Username, &u.IsActive, &u.TeamID, &teamName)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return u, nil
}

//в целом дальше буду называть одноименные методы и интуитивно должно быть понятно что они делают (надеюсь)

func (r *Repository) CreatePR(ctx context.Context, pr domain.PullRequest) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
        INSERT INTO pull_requests (id, name, author_id, status)
        VALUES ($1, $2, $3, $4)`,
		pr.ID, pr.Name, pr.AuthorID, pr.Status)

	if err != nil {
		return err
	}

	for _, revID := range pr.AssignedReviewers {
		_, err := tx.Exec(ctx, `
            INSERT INTO pr_reviewers (pr_id, reviewer_id) VALUES ($1, $2)`,
			pr.ID, revID)
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

func (r *Repository) GetPR(ctx context.Context, prID string) (*domain.PullRequest, error) {
	pr := &domain.PullRequest{}
	var statusStr string

	err := r.pool.QueryRow(ctx, `
        SELECT id, name, author_id, status, created_at, merged_at 
        FROM pull_requests WHERE id = $1`, prID).
		Scan(&pr.ID, &pr.Name, &pr.AuthorID, &statusStr, &pr.CreatedAt, &pr.MergedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pr.Status = domain.StatusEnum(statusStr)

	rows, err := r.pool.Query(ctx, "SELECT reviewer_id FROM pr_reviewers WHERE pr_id = $1", prID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var rid string
		if err := rows.Scan(&rid); err != nil {
			return nil, err
		}
		pr.AssignedReviewers = append(pr.AssignedReviewers, rid)
	}

	return pr, nil
}

func (r *Repository) MergePR(ctx context.Context, prID string) error {
	_, err := r.pool.Exec(ctx, `
        UPDATE pull_requests 
        SET status = 'MERGED', merged_at = NOW() 
        WHERE id = $1 AND status = 'OPEN'`, prID)
	return err
}

// замена одного ревьюера на другого
func (r *Repository) ReassignReviewer(ctx context.Context, prID, oldUserID, newUserID string) error {
	_, err := r.pool.Exec(ctx, `
        UPDATE pr_reviewers 
        SET reviewer_id = $1 
        WHERE pr_id = $2 AND reviewer_id = $3`,
		newUserID, prID, oldUserID)
	return err
}

func (r *Repository) GetUserPRs(ctx context.Context, userID string) ([]domain.PullRequest, error) {
	rows, err := r.pool.Query(ctx, `
        SELECT pr.id, pr.name, pr.author_id, pr.status 
        FROM pull_requests pr
        JOIN pr_reviewers rev ON pr.id = rev.pr_id
        WHERE rev.reviewer_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var prs []domain.PullRequest
	for rows.Next() {
		var pr domain.PullRequest
		var statusStr string
		if err := rows.Scan(&pr.ID, &pr.Name, &pr.AuthorID, &statusStr); err != nil {
			return nil, err
		}
		pr.Status = domain.StatusEnum(statusStr)
		prs = append(prs, pr)
	}
	return prs, nil
}

func (r *Repository) GetActiveTeamMembers(ctx context.Context, teamID int, excludeUserIDs []string) ([]string, error) {
	query := "SELECT id FROM users WHERE team_id = $1 AND is_active = true"
	args := []interface{}{teamID}

	if len(excludeUserIDs) > 0 {
		query += " AND id != ALL($2)"
		args = append(args, excludeUserIDs)
	}

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (r *Repository) GetStats(ctx context.Context) (*domain.Stats, error) {
	stats := &domain.Stats{
		TopReviewers: []domain.ReviewerStat{},
		PRCount:      make(map[string]int),
	}

	rows, err := r.pool.Query(ctx, `
        SELECT reviewer_id, COUNT(*) as cnt 
        FROM pr_reviewers 
        GROUP BY reviewer_id 
        ORDER BY cnt DESC 
        LIMIT 5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var stat domain.ReviewerStat
		if err = rows.Scan(&stat.UserID, &stat.Count); err != nil {
			return nil, err
		}
		stats.TopReviewers = append(stats.TopReviewers, stat)
	}

	rows2, err := r.pool.Query(ctx, `SELECT status, COUNT(*) FROM pull_requests GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()

	for rows2.Next() {
		var status string
		var count int
		if err = rows2.Scan(&status, &count); err != nil {
			return nil, err
		}
		stats.PRCount[status] = count
	}

	return stats, nil
}

func (r *Repository) MassDeactivateAndReassign(ctx context.Context, userIDs []string) (int, int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
        UPDATE users SET is_active = false 
        WHERE id = ANY($1) AND is_active = true`, userIDs)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to deactivate: %w", err)
	}
	deactivatedCnt := int(tag.RowsAffected())

	if deactivatedCnt == 0 {
		return 0, 0, nil
	}

	rows, err := tx.Query(ctx, `
        SELECT r.pr_id, r.reviewer_id, u.team_id, pr.author_id
        FROM pr_reviewers r
        JOIN users u ON r.reviewer_id = u.id
        JOIN pull_requests pr ON r.pr_id = pr.id
        WHERE r.reviewer_id = ANY($1) AND pr.status = 'OPEN'`, userIDs)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to find affected prs: %w", err)
	}

	type assignment struct {
		prID      string
		oldUserID string
		teamID    int
		authorID  string
	}
	var assignments []assignment

	for rows.Next() {
		var a assignment
		if err := rows.Scan(&a.prID, &a.oldUserID, &a.teamID, &a.authorID); err != nil {
			rows.Close()
			return 0, 0, err
		}
		assignments = append(assignments, a)
	}
	rows.Close()

	reassignedCnt := 0

	for _, assign := range assignments {
		var existingReviewers []string
		subRows, err := tx.Query(ctx, "SELECT reviewer_id FROM pr_reviewers WHERE pr_id = $1", assign.prID)
		if err != nil {
			return 0, 0, err
		}
		for subRows.Next() {
			var rid string
			if err = subRows.Scan(&rid); err != nil {
				subRows.Close()
				return 0, 0, err
			}
			existingReviewers = append(existingReviewers, rid)
		}
		subRows.Close()

		exclude := append([]string{assign.authorID}, existingReviewers...)

		var newReviewerID string
		err = tx.QueryRow(ctx, `
            SELECT id FROM users 
            WHERE team_id = $1 
              AND is_active = true 
              AND id != ALL($2)
            ORDER BY RANDOM() LIMIT 1`, assign.teamID, exclude).Scan(&newReviewerID)

		if errors.Is(err, pgx.ErrNoRows) {
			_, _ = tx.Exec(ctx, "DELETE FROM pr_reviewers WHERE pr_id = $1 AND reviewer_id = $2", assign.prID, assign.oldUserID)
			continue
		} else if err != nil {
			return 0, 0, err
		}

		_, err = tx.Exec(ctx, `
            UPDATE pr_reviewers SET reviewer_id = $1 
            WHERE pr_id = $2 AND reviewer_id = $3`, newReviewerID, assign.prID, assign.oldUserID)
		if err != nil {
			return 0, 0, err
		}
		reassignedCnt++
	}

	return deactivatedCnt, reassignedCnt, tx.Commit(ctx)
}
