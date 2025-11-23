package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const baseURL = "http://localhost:8080"

// структуры ответов

type TeamResponse struct {
	Team struct {
		Name string `json:"team_name"`
	} `json:"team"`
}

type PRResponse struct {
	PR struct {
		ID        string   `json:"pull_request_id"`
		Status    string   `json:"status"`
		Reviewers []string `json:"assigned_reviewers"`
	} `json:"pr"`
	ReplacedBy string `json:"replaced_by"`
}

type ErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type StatsResponse struct {
	TopReviewers []struct {
		UserID string `json:"user_id"`
		Count  int    `json:"review_count"`
	} `json:"top_reviewers"`
	PRCount map[string]int `json:"pr_count_by_status"`
}

type MassDeactivateResponse struct {
	Deactivated int `json:"deactivated_count"`
	Reassigned  int `json:"reassigned_prs_count"`
}

type UserReviewsResponse struct {
	PullRequests []struct {
		ID string `json:"pull_request_id"`
	} `json:"pull_requests"`
}

// хелперы

func randomID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, rand.Intn(1000000))
}

func post(client *http.Client, path string, data interface{}) (*http.Response, error) {
	jsonData, _ := json.Marshal(data)
	req, _ := http.NewRequest("POST", baseURL+path, bytes.NewBuffer(jsonData))
	req.Header.Set("Content-Type", "application/json")
	return client.Do(req)
}

func get(client *http.Client, path string) (*http.Response, error) {
	return client.Get(baseURL + path)
}

func decode(t *testing.T, resp *http.Response, v interface{}) {
	defer resp.Body.Close()
	err := json.NewDecoder(resp.Body).Decode(v)
	require.NoError(t, err, "json decode failed")
}

// основной флоу

func TestReviewerAssignmentFlow(t *testing.T) {
	if _, err := http.Get(baseURL + "/health"); err != nil {
		t.Skip("сервер лежит, скипаем")
	}

	client := &http.Client{Timeout: 5 * time.Second}

	teamName := randomID("team")
	user1 := randomID("u1")
	user2 := randomID("u2")
	user3 := randomID("u3")
	user4 := randomID("u4")
	prID := randomID("pr")

	// создаем команду
	t.Run("Create Team", func(t *testing.T) {
		body := map[string]interface{}{
			"team_name": teamName,
			"members": []map[string]interface{}{
				{"user_id": user1, "username": "Author", "is_active": true},
				{"user_id": user2, "username": "R1", "is_active": true},
				{"user_id": user3, "username": "R2", "is_active": true},
				{"user_id": user4, "username": "R3", "is_active": true},
			},
		}
		resp, err := post(client, "/team/add", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	// создаем пр, чекаем автоназначение
	t.Run("Create PR", func(t *testing.T) {
		body := map[string]string{
			"pull_request_id":   prID,
			"pull_request_name": "Test PR",
			"author_id":         user1,
		}
		resp, err := post(client, "/pullRequest/create", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, resp.StatusCode)

		var result PRResponse
		decode(t, resp, &result)

		assert.Equal(t, prID, result.PR.ID)
		assert.Len(t, result.PR.Reviewers, 2)
		assert.NotContains(t, result.PR.Reviewers, user1)
	})

	// переназначаем ревьюера
	t.Run("Reassign Reviewer", func(t *testing.T) {
		targetOld := user2
		body := map[string]string{"pull_request_id": prID, "old_user_id": targetOld}

		resp, err := post(client, "/pullRequest/reassign", body)
		require.NoError(t, err)

		// если рандом не назначил user2, пробуем user3
		if resp.StatusCode == http.StatusConflict {
			targetOld = user3
			body["old_user_id"] = targetOld
			resp, _ = post(client, "/pullRequest/reassign", body)
		}

		require.Equal(t, http.StatusOK, resp.StatusCode)

		var result PRResponse
		decode(t, resp, &result)
		assert.NotEmpty(t, result.ReplacedBy)
		assert.NotEqual(t, targetOld, result.ReplacedBy)
	})

	// проверяем что пр есть в списке у юзера
	t.Run("Get User Reviews", func(t *testing.T) {
		// перебираем возможных ревьюверов чтобы найти у кого пр
		for _, u := range []string{user2, user3, user4} {
			resp, err := get(client, fmt.Sprintf("/users/getReview?user_id=%s", u))
			require.NoError(t, err)

			if resp.StatusCode == http.StatusOK {
				var res UserReviewsResponse
				decode(t, resp, &res)
				if len(res.PullRequests) > 0 {
					assert.Equal(t, prID, res.PullRequests[0].ID)
				}
			}
		}
	})

	// мержим
	t.Run("Merge PR", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/merge", map[string]string{"pull_request_id": prID})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	// идемпотентность мержа
	t.Run("Merge PR Idempotency", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/merge", map[string]string{"pull_request_id": prID})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	// попытка поменять ревьювера в закрытом пр
	t.Run("Fail Reassign After Merge", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/reassign", map[string]string{
			"pull_request_id": prID,
			"old_user_id":     user4,
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, resp.StatusCode)
	})
}

// краевые случаи

func TestEdgeCases(t *testing.T) {
	if _, err := http.Get(baseURL + "/health"); err != nil {
		t.Skip("сервер лежит")
	}
	client := &http.Client{Timeout: 5 * time.Second}

	// дубликат команды
	t.Run("Duplicate Team Error", func(t *testing.T) {
		name := randomID("dup_team")
		body := map[string]interface{}{
			"team_name": name,
			"members":   []map[string]interface{}{{"user_id": randomID("u"), "username": "X", "is_active": true}},
		}
		_, _ = post(client, "/team/add", body)
		resp, err := post(client, "/team/add", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	// автор не найден
	t.Run("Author Not Found", func(t *testing.T) {
		body := map[string]string{
			"pull_request_id":   randomID("pr"),
			"pull_request_name": "Ghost",
			"author_id":         "ghost_999",
		}
		resp, err := post(client, "/pullRequest/create", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	// дубликат пр
	t.Run("Duplicate PR Error", func(t *testing.T) {
		team := randomID("dup_pr_team")
		author := randomID("dup_author")

		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members":   []map[string]interface{}{{"user_id": author, "username": "A", "is_active": true}},
		})

		prBody := map[string]string{
			"pull_request_id":   randomID("dup_pr"),
			"pull_request_name": "Dup Test",
			"author_id":         author,
		}
		_, _ = post(client, "/pullRequest/create", prBody)
		resp, err := post(client, "/pullRequest/create", prBody)
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, resp.StatusCode)
	})

	// некем заменить ревьювера
	t.Run("Reassign No Candidates", func(t *testing.T) {
		team := randomID("small_team")
		auth := randomID("small_auth")
		rev := randomID("small_rev")

		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members": []map[string]interface{}{
				{"user_id": auth, "username": "A", "is_active": true},
				{"user_id": rev, "username": "B", "is_active": true},
			},
		})

		pid := randomID("small_pr")
		_, _ = post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   pid,
			"pull_request_name": "Small",
			"author_id":         auth,
		})

		resp, err := post(client, "/pullRequest/reassign", map[string]string{
			"pull_request_id": pid,
			"old_user_id":     rev,
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, resp.StatusCode)
	})

	// одинокий волк (0 ревьюверов, валидный кейс)
	t.Run("Lone Wolf Zero Reviewers", func(t *testing.T) {
		team := randomID("lone_team")
		author := randomID("lone_wolf")

		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members":   []map[string]interface{}{{"user_id": author, "username": "Wolf", "is_active": true}},
		})

		resp, err := post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   randomID("lone_pr"),
			"pull_request_name": "Alone",
			"author_id":         author,
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, resp.StatusCode)

		var res PRResponse
		decode(t, resp, &res)
		assert.Empty(t, res.PR.Reviewers, "тут пусто должно быть")
	})

	// несуществующий пр
	t.Run("Reassign Fake PR", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/reassign", map[string]string{
			"pull_request_id": "fake_12345",
			"old_user_id":     "some_user",
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	// битый json
	t.Run("Malformed JSON", func(t *testing.T) {
		req, _ := http.NewRequest("POST", baseURL+"/team/add", bytes.NewBuffer([]byte("{bad_json")))
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})
}

// доп функционал

func TestAdditionalFeatures(t *testing.T) {
	if _, err := http.Get(baseURL + "/health"); err != nil {
		t.Skip("сервер лежит")
	}
	client := &http.Client{Timeout: 5 * time.Second}

	// статистика
	t.Run("Get Statistics", func(t *testing.T) {
		team := randomID("stat_team")
		u1 := randomID("stat_u1")
		u2 := randomID("stat_u2")

		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members": []map[string]interface{}{
				{"user_id": u1, "username": "A", "is_active": true},
				{"user_id": u2, "username": "B", "is_active": true},
			},
		})
		_, _ = post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   randomID("stat_pr"),
			"pull_request_name": "Stat",
			"author_id":         u1,
		})

		resp, err := get(client, "/stats")
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)

		var stats StatsResponse
		decode(t, resp, &stats)
		assert.GreaterOrEqual(t, stats.PRCount["OPEN"], 1)
	})

	// масс деактивация и переназначение
	t.Run("Mass Deactivation And Reassign", func(t *testing.T) {
		team := randomID("mass_team")
		auth := randomID("mass_auth")
		u1 := randomID("mass_u1")
		u2 := randomID("mass_u2")
		u3 := randomID("mass_u3")

		// команда с запасом
		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members": []map[string]interface{}{
				{"user_id": auth, "username": "A", "is_active": true},
				{"user_id": u1, "username": "B", "is_active": true},
				{"user_id": u2, "username": "C", "is_active": true},
				{"user_id": u3, "username": "D", "is_active": true},
			},
		})

		prID := randomID("mass_pr")
		resp, _ := post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   prID,
			"pull_request_name": "Mass",
			"author_id":         auth,
		})

		var prRes PRResponse
		decode(t, resp, &prRes)
		require.NotEmpty(t, prRes.PR.Reviewers, "список ревьюверов пуст")

		// берем первого попавшегося
		victim := prRes.PR.Reviewers[0]

		// вырубаем его
		deactResp, err := post(client, "/users/massDeactivate", map[string]interface{}{
			"user_ids": []string{victim},
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, deactResp.StatusCode)

		var deactRes MassDeactivateResponse
		decode(t, deactResp, &deactRes)

		assert.Equal(t, 1, deactRes.Deactivated)
		assert.Equal(t, 1, deactRes.Reassigned)
	})
}
