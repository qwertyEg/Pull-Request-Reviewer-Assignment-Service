package domain

import "time"

type StatusEnum string //кастомный тип чтоб не было опечаток (например OPNE вместо OPEN)

const (
	StatusOpen   StatusEnum = "OPEN"
	StatusMerged StatusEnum = "MERGED"
)

// Структура команды
type Team struct {
	ID      int    `json:"-"` //это поле блочу тк это поле это внутренний ключ из БД
	Name    string `json:"team_name"`
	Members []User `json:"members"`
}

// Пользователь
type User struct {
	ID       string `json:"user_id"`
	Username string `json:"username"`
	IsActive bool   `json:"is_active"`
	TeamID   int    `json:"-"` //аналогично полю ID из Team Struct
}

// задача на ревью
type PullRequest struct {
	ID                string     `json:"pull_request_id"`
	Name              string     `json:"pull_request_name"`
	AuthorID          string     `json:"author_id"`
	Status            StatusEnum `json:"status"`
	AssignedReviewers []string   `json:"assigned_reviewers"`   //я не использую здесь []User чтобы не тащить из базы полные объкты юзеров
	CreatedAt         time.Time  `json:"created_at,omitempty"` // чтоб не засорять если поля нет - omitempty
	MergedAt          *time.Time `json:"merged_at,omitempty"`  //пул реквест может быть открыт тогда значение будет nill
}

// для GET /stats
type Stats struct {
	TopReviewers []ReviewerStat `json:"top_reviewers"`      //топ загруженных стахновцев(ревьюеров) (в repository.go я беру топ-5 самых загруженных чтоб не тянуть всех)
	PRCount      map[string]int `json:"pr_count_by_status"` //сколько PR сейчас в работе сколько закрыто
}

type ReviewerStat struct {
	UserID string `json:"user_id"`      //кто ревьюер
	Count  int    `json:"review_count"` //сколько раз его назначили
}

// запрос массовой деактивации
type MassDeactivateRequest struct {
	UserIDs []string `json:"user_ids"` //список айди которые нужно отключить
}

type MassDeactivateResponse struct {
	DeactivatedCount int `json:"deactivated_count"`    //сколько реально отклбчили
	ReassignedPRs    int `json:"reassigned_prs_count"` //сколько PR получили новых ревьюеров
}
