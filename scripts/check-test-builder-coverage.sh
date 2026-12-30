#!/usr/bin/env bash
# Из корня проекта с изолированной БД PostgreSQL 17 из инструкции README.
set -euo pipefail

server=(tests test_data test_read test_validation test_threshold test_structure test_write)
shared_server=(search)

client=(
    admin/src/Tests/{gradingScale,helpers,numbers,sections,structure,summary}.js
    admin/src/Tests/{testResponse,testSave,useTest}.js
    admin/src/Tests/TestCard/{helpers,GradingScale/useBoundaries,SectionSettings/Navigation/helpers}.js
    admin/src/Tests/TestCard/TestStructure/{useStructure,QuestionPicker/useQuestionPicker,Summary/helpers}.js
)
shared_client=(
    admin/src/AdminWorkspace/{useAdminWorkspace,RecordTable/RecordRow/helpers}.js
    admin/src/{App/useCardSession,Questions/useQuestionUsage,RecordCard/useCardError}.js
    admin/src/{structure-api,useInfiniteList}.js
)

# tests/coverage.sh читает состав отчёта без запуска Go и Node.
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Конструктор" \
        tests/test-builder.test.mjs tests/test-publication.test.mjs tests/test-preview.test.mjs
fi
