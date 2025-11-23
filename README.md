
# PR Reviewer Assignment Service

Это сервис для автоматического назначения ревьюверов на PR


-----

## Как запускать

Настроил чтобы можно было запускать одной командой с помощью мейкфайла

### Команды

Запуск сервиса (поднимет Postgres, накатит миграции и запустит приложение):

```bash
make run
# или напрямую собрать докер
docker-compose up --build -d
```

Сервис будет доступен по адресу: `http://localhost:8080` и еще когда запустите сервис там улыбочка чтоб проверяющий тоже улыбался когда работу будет проверять

Вот еще команды из `Makefile` которые удобно использовать:

  * `make test` — прогон интеграционных тестов (реальные запросы к живому API)
  * `make lint` — проверка кода линтером (запускается в Docker, чтобы не зависеть от версий на ПК)
  * `make clean` — полная очистка (удаляет контейнеры и данные базы)
  * `make fmt` - go fmt

-----

## Linter

В проекте настроен **golangci-lint**. Я использую его через Docker, чтобы гарантировать, что код пройдет проверку в CI/CD

**Конфиг `.golangci.yaml` включает:**

  * `errcheck` — чтобы я случайно не пропустил ошибку (например, при откате транзакции).
  * `govet` (с `check-shadowing`) — ловит  ошибки с затенением переменных, то есть когда `err :=` внутри `if` перекрывает внешнюю ошибку
  * `ineffassign` — находит бесполезный код
  * `gofmt` — следит за стилем

-----

## Технические решения и Стек

### у меня в проекте версия go 1.23.0 

Я изначально начал делать на 1.24.0, но столкнулся с адом зависимостей (из-за линтер чекера)
Чтобы не городить костыли с `nightly` сборками и гарантировать стабильность CI пайплайна, я просто зафиксировал версию на **1.23.0**

### Почему я выбрал `chi`, а не `net/http`
 В `chi` очень удобно вешать логирование и `recoverer` чтобы паника не роняла сервер

### Работа с бд (`pgx/v5`)

Использую `pgxpool`. Это позволяет держать **пул соединений**. Если придет например 100 запросов одновременно, мы не будем тратить время на 100 рукопожатий с базой, а возьмем готовые соединения. Просто быстрее

-----

## Немного подробностей про код

### 1\. Идемпотентность Мержа

В задании было требование: операция merge должна быть идемпотентной. То есть, если я 10 раз нажму кнопку Merge, ничего не должно сломаться, и я должен получить один и тот же ответ

Я решил это проверкой статуса прямо перед выполнением. Если PR уже вмержен то просто возвращаем ОК

```go
// фргамент кода из internal/service/pr_service.go

func (s *PRService) MergePR(ctx context.Context, prID string) (*domain.PullRequest, error) {
    // ...получаем PR

    //если уже вмержен то выходим без ошибки
    if pr.Status == domain.StatusMerged {
        return pr, nil 
    }

    // иначе идем обнавлять в базу
    if err := s.repo.MergePR(ctx, prID); err != nil {
        return nil, err
    }
    // ...
}
```

### 2\. Массовая деактивация 

В бонусном задании нужно было массово отключать пользователей и переназначать их задачи. Проблема следующая если мы отключим юзера, но не переназначим его задачи, система придет в неконсистентное состояние

Поэтому я использовал **SQL-транзакцию**. Либо всё выполнится успешно, либо (если упадет на середине) база откатится назад, как будто ничего не было

```go
// код из internal/storage/postgres/repository.go

func (r *Repository) MassDeactivateAndReassign(...) (int, int, error) {
    tx, err := r.pool.Begin(ctx) // старт транзакции
    if err != nil { return 0, 0, err }
    defer func() { _ = tx.Rollback(ctx) }() // откат при ошибке

    // 1) деактивируем пользователей
    // 2) Иищем их активные ПР
    // 3) Ищем замену и обновляем таблицу
    
    return deactivatedCnt, reassignedCnt, tx.Commit(ctx) // фиксируем только в конце
}
```

-----

## Бонусные фичи

Я реализовал все доп задания:

1.  **Статистика (`GET /stats`)**: Показывает топ ревьюверов и количество открытых PR
2.  **Массовая деактивация**: Метод выше
3.  **Тесты**: Написаны E2E тесты, которые поднимают сервис и проверяют сценарии посредством черного ящика

### Пример работы из термина скопипастил выводы чтобы кучу скриншотов не вставлять

**1. Успешный прогон тестов (`make test`):**

```bash
make test
```

```text
=== RUN   TestReviewerAssignmentFlow
=== RUN   TestReviewerAssignmentFlow/Create_Team
=== RUN   TestReviewerAssignmentFlow/Create_PR
=== RUN   TestReviewerAssignmentFlow/Reassign_Reviewer
=== RUN   TestReviewerAssignmentFlow/Get_User_Reviews
=== RUN   TestReviewerAssignmentFlow/Merge_PR
=== RUN   TestReviewerAssignmentFlow/Merge_PR_Idempotency
=== RUN   TestReviewerAssignmentFlow/Fail_Reassign_After_Merge
--- PASS: TestReviewerAssignmentFlow (0.07s)
    --- PASS: TestReviewerAssignmentFlow/Create_Team (0.02s)
    --- PASS: TestReviewerAssignmentFlow/Create_PR (0.01s)
    --- PASS: TestReviewerAssignmentFlow/Reassign_Reviewer (0.00s)
    --- PASS: TestReviewerAssignmentFlow/Get_User_Reviews (0.00s)
    --- PASS: TestReviewerAssignmentFlow/Merge_PR (0.00s)
    --- PASS: TestReviewerAssignmentFlow/Merge_PR_Idempotency (0.00s)
    --- PASS: TestReviewerAssignmentFlow/Fail_Reassign_After_Merge (0.00s)
=== RUN   TestEdgeCases
=== RUN   TestEdgeCases/Duplicate_Team_Error
=== RUN   TestEdgeCases/Author_Not_Found
=== RUN   TestEdgeCases/Duplicate_PR_Error
=== RUN   TestEdgeCases/Reassign_No_Candidates
=== RUN   TestEdgeCases/Lone_Wolf_Zero_Reviewers
=== RUN   TestEdgeCases/Reassign_Fake_PR
=== RUN   TestEdgeCases/Malformed_JSON
--- PASS: TestEdgeCases (0.02s)
    --- PASS: TestEdgeCases/Duplicate_Team_Error (0.00s)
    --- PASS: TestEdgeCases/Author_Not_Found (0.00s)
    --- PASS: TestEdgeCases/Duplicate_PR_Error (0.00s)
    --- PASS: TestEdgeCases/Reassign_No_Candidates (0.00s)
    --- PASS: TestEdgeCases/Lone_Wolf_Zero_Reviewers (0.00s)
    --- PASS: TestEdgeCases/Reassign_Fake_PR (0.00s)
    --- PASS: TestEdgeCases/Malformed_JSON (0.00s)
=== RUN   TestAdditionalFeatures
=== RUN   TestAdditionalFeatures/Get_Statistics
=== RUN   TestAdditionalFeatures/Mass_Deactivation_And_Reassign
--- PASS: TestAdditionalFeatures (0.01s)
    --- PASS: TestAdditionalFeatures/Get_Statistics (0.00s)
    --- PASS: TestAdditionalFeatures/Mass_Deactivation_And_Reassign (0.01s)
PASS
ok  	github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/tests	0.903s
```


**2. Работа API (на примере создание команды):**

**Запрос:**
```bash
curl -X POST http://localhost:8080/team/add \
-H "Content-Type: application/json" \
-d '{
  "team_name": "backend",
  "members": [
    {"user_id": "u1", "username": "Egor", "is_active": true},
    {"user_id": "u2", "username": "Egorik", "is_active": true}
  ]
}'
```

Ответ (201 Created):

```json
{
  "team": {
    "team_name": "backend",
    "members": [
      {
        "user_id": "u1",
        "username": "Egor",
        "is_active": true
      },
      {
        "user_id": "u2",
        "username": "Egorik",
        "is_active": true
      }
    ]
  }
}
```



**3. Ошибка при попытке изменить закрытый PR:**

```json
// POST /pullRequest/reassign (на MERGED PR)
{
    "error": {
        "code": "PR_MERGED",
        "message": "cannot reassign on merged PR"
    }
}
```

-----

## CI/CD

В репозитории настроен **GitHub Actions**. При каждом пуше:

1.  Поднимается окружение (Ubuntu + Postgres)
2.  Скачивается линтер и проверяет код
3.  Запускаются тесты

## тесты

написаны полноценные интеграционные e2e тесты которые поднимают сервис и стучатся в него по http как реальный клиент
находятся в папке `tests/` и запускаются одной командой `make test`

### что они проверяюь

**основной флоу (happy path)**
* `Create Team` — создаем команду и наполняем ее юзерами
* `Create PR` — проверяем что сервис сам назначил двух рандомных ревьюверов и не включил туда автора
* `Reassign` — меняем одного ревьювера на другого и смотрим что база обновилась
* `Merge` — закрываем пр и проверяем статус
* `Security check` — убеждаемся что после мержа нельзя менять ревьюверов (получаем ошибку конфликта)

**краевые случаи (edge cases)**
* `Lone Wolf` — если в команде только автор сервис не падает а просто создает пр без ревьюверов
* `No Candidates` — пробуем поменять ревьювера когда менять не на кого и ловим корректную ошибку
* `Validation` — шлем дубликаты команд несуществующих авторов и битый json чтобы проверить что сервис вежливо посылает а не падает с паникой

**бонусные фичи**
* `Stats` — дергаем ручку статистики и проверяем что цифры сходятся
* `Mass Deactivation` — эмулируем увольнение сотрудника: деактивируем его и проверяем что сервис автоматически переназначил его задачи на коллег