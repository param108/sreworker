.PHONY: db-create db-drop db-reset build run test clean migrate migrate-down migrate-create

DB_NAME ?= sreworker
DB_USER ?= sreworker
DB_PASS ?= sreworker
DATABASE_URL ?= postgres://$(DB_USER):$(DB_PASS)@localhost:5432/$(DB_NAME)?sslmode=disable

db-create:
	sudo -u postgres psql -c "CREATE USER $(DB_USER) WITH PASSWORD '$(DB_PASS)';" || true
	sudo -u postgres createdb -O $(DB_USER) $(DB_NAME)
	sudo -u postgres psql -d $(DB_NAME) -c "GRANT ALL PRIVILEGES ON DATABASE $(DB_NAME) TO $(DB_USER);"
	sudo -u postgres psql -d $(DB_NAME) -c "GRANT ALL PRIVILEGES ON SCHEMA public TO $(DB_USER);"

db-drop:
	sudo -u postgres dropdb --if-exists $(DB_NAME)
	sudo -u postgres psql -c "DROP USER IF EXISTS $(DB_USER);"

db-reset: db-drop db-create

build:
	go build -o sreworker ./cmd/server

build-mcp:
	go build -o mcpserver ./cmd/mcpserver

run: build
	./sreworker

run-mcp: build-mcp
	./mcpserver

test:
	go test ./...

clean:
	rm -f sreworker mcpserver

# Migration commands using golang-migrate CLI
migrate:
	migrate -path migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1

migrate-version:
	migrate -path migrations -database "$(DATABASE_URL)" version

migrate-force:
	migrate -path migrations -database "$(DATABASE_URL)" force $(VERSION)

migrate-create:
	migrate create -ext sql -dir migrations -seq $(NAME)

