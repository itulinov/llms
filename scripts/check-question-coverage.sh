#!/usr/bin/env bash
# Из корня проекта с изолированной БД PostgreSQL 17 из инструкции README.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/testing-coverage.sh

server=(question_data question_conditions question_validation questions question_usage)
shared_server=(search)

# Включаем всю логику карточки и её хуки, без JSX и реэкспортов index.js.
client=(
    admin/src/Questions/{answers,conditions,conversion,helpers,questionSave}.js
    admin/src/Questions/{useQuestion,useQuestionAnswers,useQuestionError,useQuestionUsage}.js
)
shared_client=(admin/src/structure-api.js)

check_module_coverage "Банк вопросов" tests/questions.test.mjs
