#!/usr/bin/env bash
# Из корня проекта с изолированной БД PostgreSQL 17 из инструкции README.
set -euo pipefail

server=(
    test_snapshot test_snapshot_read test_snapshot_validation
    test_publish test_versions test_restore test_variant test_grading
    test_result test_attempt test_attempt_time test_attempt_result test_player_data
    test_preview test_preview_session test_preview_assignment test_preview_attempt
)
shared_server=(
    auth main tests test_data test_read test_structure test_validation test_threshold
    question_conditions
)

client=(
    admin/src/Tests/{publication,usePublication,preview}.js
    admin/src/Tests/TestCard/Publications/{helpers,useVersions}.js
    admin/src/Tests/TestCard/Publications/VersionDetails/{helpers,useVersionDetails}.js
    admin/src/Tests/TestCard/Preview/{usePreview,Timing/useTimer}.js
    admin/src/Tests/TestCard/Preview/{Introduction,Question,Result}/helpers.js
)
shared_client=(
    admin/src/Tests/{helpers,numbers,sections,summary}.js
    admin/src/Tests/{TestCard/helpers,structure,testResponse,testSave,useTest}.js
    admin/src/Questions/conditions.js
    admin/src/{structure-api,useInfiniteList}.js
)

# tests/coverage.sh читает состав отчёта без запуска Go и Node.
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Публикации и предпросмотр" \
        tests/test-builder.test.mjs tests/test-publication.test.mjs tests/test-preview.test.mjs
fi
