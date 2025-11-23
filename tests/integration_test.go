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
	require.NoError(t, err, "Failed to decode JSON response")
}

func TestReviewerAssignmentFlow(t *testing.T) {
	if _, err := http.Get(baseURL + "/health"); err != nil {
		t.Skip("Server is not running. Skipping integration tests.")
	}

	client := &http.Client{Timeout: 5 * time.Second}

	teamName := randomID("team")
	user1 := randomID("u1") // Автор
	user2 := randomID("u2") // Ревьювер 1
	user3 := randomID("u3") // Ревьювер 2
	user4 := randomID("u4") // Запасной
	prID := randomID("pr")

	// 1. Создание команды
	t.Run("Create Team", func(t *testing.T) {
		body := map[string]interface{}{
			"team_name": teamName,
			"members": []map[string]interface{}{
				{"user_id": user1, "username": "Author", "is_active": true},
				{"user_id": user2, "username": "Reviewer1", "is_active": true},
				{"user_id": user3, "username": "Reviewer2", "is_active": true},
				{"user_id": user4, "username": "Reviewer3", "is_active": true},
			},
		}
		resp, err := post(client, "/team/add", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	// 2. Создание PR
	t.Run("Create PR and Check Auto-Assignment", func(t *testing.T) {
		body := map[string]string{
			"pull_request_id":   prID,
			"pull_request_name": "Integration Test PR",
			"author_id":         user1,
		}
		resp, err := post(client, "/pullRequest/create", body)
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, resp.StatusCode)

		var result PRResponse
		decode(t, resp, &result)

		assert.Equal(t, prID, result.PR.ID)
		assert.Equal(t, "OPEN", result.PR.Status)
		assert.Len(t, result.PR.Reviewers, 2)
		assert.NotContains(t, result.PR.Reviewers, user1)
	})

	// 3. Переназначение
	t.Run("Reassign Reviewer", func(t *testing.T) {
		// Берем первого попавшегося кандидата, который НЕ является текущим ревьювером (это user4 или тот, кто не попал в выборку)
		// Но проще: берем ID одного из текущих ревьюверов и меняем его.
		// Нам нужно знать текущих. Мы не сохранили их из прошлого шага в переменную, но можем попробовать "вслепую" user2.
		// Если user2 не ревьювер, получим 409, тогда попробуем user3.

		targetOld := user2
		body := map[string]string{"pull_request_id": prID, "old_user_id": targetOld}

		resp, err := post(client, "/pullRequest/reassign", body)
		require.NoError(t, err)

		if resp.StatusCode == http.StatusConflict {
			// Значит user2 не был ревьювером, попробуем user3
			targetOld = user3
			body["old_user_id"] = targetOld
			resp, _ = post(client, "/pullRequest/reassign", body)
		}

		require.Equal(t, http.StatusOK, resp.StatusCode)

		var result PRResponse
		decode(t, resp, &result)

		assert.NotEmpty(t, result.ReplacedBy)
		assert.NotEqual(t, targetOld, result.ReplacedBy)
		assert.Contains(t, result.PR.Reviewers, result.ReplacedBy)
	})

	// 4. Merge
	t.Run("Merge PR", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/merge", map[string]string{"pull_request_id": prID})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	// 5. Ошибка при изменении Merged PR
	t.Run("Fail Reassign After Merge", func(t *testing.T) {
		resp, err := post(client, "/pullRequest/reassign", map[string]string{
			"pull_request_id": prID,
			"old_user_id":     user4, // Неважно кого, главное статус PR
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, resp.StatusCode)
	})
}

func TestAdditionalFeatures(t *testing.T) {
	if _, err := http.Get(baseURL + "/health"); err != nil {
		t.Skip("Server is not running")
	}
	client := &http.Client{Timeout: 5 * time.Second}

	// --- Тест Статистики ---
	t.Run("Get Statistics", func(t *testing.T) {
		// Создаем данные, чтобы статистика точно не была пустой
		team := randomID("stat_team")
		u1 := randomID("stat_u1")
		u2 := randomID("stat_u2")

		// Создаем команду из 2 человек
		// Игнорируем ошибку для линтера, т.к. это подготовка данных
		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members": []map[string]interface{}{
				{"user_id": u1, "username": "A", "is_active": true},
				{"user_id": u2, "username": "B", "is_active": true},
			},
		})
		// Создаем PR от u1 -> u2 будет ревьювером
		_, _ = post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   randomID("stat_pr"),
			"pull_request_name": "Stat PR",
			"author_id":         u1,
		})

		// Запрашиваем статистику
		resp, err := get(client, "/stats")
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)

		var stats StatsResponse
		decode(t, resp, &stats)

		// Проверяем, что есть счетчики
		assert.GreaterOrEqual(t, stats.PRCount["OPEN"], 1)
		// Проверяем, что u2 попал в топ (он должен быть там с count >= 1)
		found := false
		for _, r := range stats.TopReviewers {
			if r.UserID == u2 {
				found = true
				assert.GreaterOrEqual(t, r.Count, 1)
				break
			}
		}
		assert.True(t, found, "Reviewer u2 should be in top stats")
	})

	// --- Тест Массовой деактивации ---
	t.Run("Mass Deactivation And Reassign", func(t *testing.T) {
		// Сценарий:
		// Команда: Автор(A), Уходящий(B), Оставшийся(C).
		// PR создан Автором(A). Ревьюверы: B и C (автоматически).
		// Деактивируем B. Его задача должна перейти на кого-то другого.
		// Но в команде только A, B, C. А автор A. B уходит.
		// Если C уже назначен, то переназначить на C нельзя (дубль).
		// Значит, нужен 4-й участник (D), чтобы было на кого перекинуть.

		team := randomID("mass_team")
		author := randomID("mass_author")
		goneUser := randomID("mass_gone") // Его уволим
		stayUser := randomID("mass_stay") // Он останется
		newUser := randomID("mass_new")   // На него должно перепасть

		_, _ = post(client, "/team/add", map[string]interface{}{
			"team_name": team,
			"members": []map[string]interface{}{
				{"user_id": author, "username": "Author", "is_active": true},
				{"user_id": goneUser, "username": "Gone", "is_active": true},
				{"user_id": stayUser, "username": "Stay", "is_active": true},
				{"user_id": newUser, "username": "New", "is_active": true},
			},
		})

		prID := randomID("mass_pr")
		resp, _ := post(client, "/pullRequest/create", map[string]string{
			"pull_request_id":   prID,
			"pull_request_name": "Mass Test",
			"author_id":         author,
		})

		// Проверяем, стал ли goneUser ревьювером. Это рандом.
		var prRes PRResponse
		decode(t, resp, &prRes)

		isGoneUserReviewer := false
		for _, r := range prRes.PR.Reviewers {
			if r == goneUser {
				isGoneUserReviewer = true
			}
		}

		// Если рандом не выбрал goneUser, принудительно назначим его вместо первого ревьювера
		if !isGoneUserReviewer {
			victim := prRes.PR.Reviewers[0]
			_, _ = post(client, "/pullRequest/reassign", map[string]string{
				"pull_request_id": prID,
				"old_user_id":     victim,
			})
			// Теперь нам нужно убедиться, что на место victim встал goneUser.
			// Но reassign тоже рандомный.
			// Чтобы тест был 100% надежным в "черном ящике", сложно управлять рандомом.
			// Упростим: просто деактивируем того, кто РЕАЛЬНО был назначен.
			goneUser = prRes.PR.Reviewers[0]
		}

		// Деактивируем goneUser
		deactResp, err := post(client, "/users/massDeactivate", map[string]interface{}{
			"user_ids": []string{goneUser},
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, deactResp.StatusCode)

		var deactRes MassDeactivateResponse
		decode(t, deactResp, &deactRes)

		// Проверки
		assert.Equal(t, 1, deactRes.Deactivated)
		assert.Equal(t, 1, deactRes.Reassigned)

		// Проверим, что у goneUser больше нет ревью (опционально)
		// Проверим, что кто-то другой получил ревью
		// Но самое главное - ответ сервера 200 и счетчики верны.
	})
}
