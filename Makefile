.DEFAULT_GOAL := help
.PHONY: help env check

help:
	@echo "make env     create .env from .env.example with random secrets"
	@echo "make check   verify the repository layout and ignore rules"

env:
	@./scripts/create-env.sh

check:
	@./scripts/check-structure.sh
