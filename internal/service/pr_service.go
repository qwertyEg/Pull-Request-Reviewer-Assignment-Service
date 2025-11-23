package service

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/domain"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/storage/postgres"
)

var (
	ErrTeamExists  = errors.New("team already exists")
	ErrPRExists    = errors.New("pull request already exists")
	ErrPRMerged    = errors.New("cannot reassign on merged PR")
	ErrNotAssigned = errors.New("reviewer is not assigned to this PR")
	ErrNoCandidate = errors.New("no active replacement candidate in team")
	ErrNotFound    = errors.New("resource not found")
)

type PRService struct {
	repo *postgres.Repository
}

func NewPRService(repo *postgres.Repository) *PRService {
	return &PRService{repo: repo}
}

func (s *PRService) CreateTeam(ctx context.Context, team domain.Team) error {
	if len(team.Name) == 0 || len(team.Members) == 0 {
		return fmt.Errorf("team name and members are required")
	}
	for _, m := range team.Members {
		if m.ID == "" || m.Username == "" {
			return fmt.Errorf("invalid member data")
		}
	}

	err := s.repo.CreateTeam(ctx, team)
	if err != nil && err.Error() == "team already exists" {
		return ErrTeamExists
	}
	return err
}

func (s *PRService) GetTeam(ctx context.Context, name string) (*domain.Team, error) {
	t, err := s.repo.GetTeamByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, ErrNotFound
	}
	return t, nil
}

func (s *PRService) SetUserActive(ctx context.Context, userID string, isActive bool) (*domain.User, error) {
	found, err := s.repo.SetUserActive(ctx, userID, isActive)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return s.repo.GetUser(ctx, userID)
}

func (s *PRService) GetUserPRs(ctx context.Context, userID string) (*domain.User, []domain.PullRequest, error) {
	u, err := s.repo.GetUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	if u == nil {
		return nil, nil, ErrNotFound
	}

	prs, err := s.repo.GetUserPRs(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	return u, prs, nil
}

func (s *PRService) CreatePR(ctx context.Context, pr domain.PullRequest) (*domain.PullRequest, error) {
	author, err := s.repo.GetUser(ctx, pr.AuthorID)
	if err != nil {
		return nil, err
	}
	if author == nil {
		return nil, ErrNotFound
	}

	candidates, err := s.repo.GetActiveTeamMembers(ctx, author.TeamID, []string{author.ID})
	if err != nil {
		return nil, err
	}

	reviewers := selectRandomReviewers(candidates, 2)

	pr.Status = domain.StatusOpen
	pr.AssignedReviewers = reviewers
	pr.CreatedAt = time.Now()

	if err := s.repo.CreatePR(ctx, pr); err != nil {
		return nil, ErrPRExists
	}

	return &pr, nil
}

func (s *PRService) MergePR(ctx context.Context, prID string) (*domain.PullRequest, error) {
	pr, err := s.repo.GetPR(ctx, prID)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, ErrNotFound
	}

	if pr.Status == domain.StatusMerged {
		return pr, nil
	}

	if err := s.repo.MergePR(ctx, prID); err != nil {
		return nil, err
	}

	pr.Status = domain.StatusMerged
	now := time.Now()
	pr.MergedAt = &now
	return pr, nil
}

func (s *PRService) ReassignReviewer(ctx context.Context, prID, oldUserID string) (*domain.PullRequest, string, error) {
	pr, err := s.repo.GetPR(ctx, prID)
	if err != nil {
		return nil, "", err
	}
	if pr == nil {
		return nil, "", ErrNotFound
	}

	if pr.Status == domain.StatusMerged {
		return nil, "", ErrPRMerged
	}

	isAssigned := false
	for _, r := range pr.AssignedReviewers {
		if r == oldUserID {
			isAssigned = true
			break
		}
	}
	if !isAssigned {
		return nil, "", ErrNotAssigned
	}

	oldUser, err := s.repo.GetUser(ctx, oldUserID)
	if err != nil {
		return nil, "", err
	}
	if oldUser == nil {
		return nil, "", ErrNotFound
	}

	excludeIDs := []string{pr.AuthorID}
	excludeIDs = append(excludeIDs, pr.AssignedReviewers...)

	candidates, err := s.repo.GetActiveTeamMembers(ctx, oldUser.TeamID, excludeIDs)
	if err != nil {
		return nil, "", err
	}

	if len(candidates) == 0 {
		return nil, "", ErrNoCandidate
	}

	newReviewerID := selectRandomReviewers(candidates, 1)[0]

	if err := s.repo.ReassignReviewer(ctx, prID, oldUserID, newReviewerID); err != nil {
		return nil, "", err
	}

	for i, r := range pr.AssignedReviewers {
		if r == oldUserID {
			pr.AssignedReviewers[i] = newReviewerID
			break
		}
	}

	return pr, newReviewerID, nil
}

func selectRandomReviewers(candidates []string, n int) []string {
	if len(candidates) <= n {
		return candidates
	}

	shuffled := make([]string, len(candidates))
	copy(shuffled, candidates)

	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	r.Shuffle(len(shuffled), func(i, j int) {
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	})

	return shuffled[:n]
}

func (s *PRService) GetStats(ctx context.Context) (*domain.Stats, error) {
	return s.repo.GetStats(ctx)
}

func (s *PRService) MassDeactivate(ctx context.Context, userIDs []string) (*domain.MassDeactivateResponse, error) {
	if len(userIDs) == 0 {
		return &domain.MassDeactivateResponse{}, nil
	}

	deactivated, reassigned, err := s.repo.MassDeactivateAndReassign(ctx, userIDs)
	if err != nil {
		return nil, err
	}

	return &domain.MassDeactivateResponse{
		DeactivatedCount: deactivated,
		ReassignedPRs:    reassigned,
	}, nil
}
