.PHONY: run stop rebuild logs

run:
	docker-compose up --build -d
	@echo "Запустили сервер на http://localhost:8080 =)"

stop:
	docker-compose down

clean:
	docker-compose down -v

logs:
	docker-compose logs -f

test:
	go test ./... -v

fmt:
	go fmt ./...

lint:
	docker run --rm -v $$(pwd):/app -w /app golangci/golangci-lint:v1.61.0 golangci-lint run -v --modules-download-mode=vendor ./...