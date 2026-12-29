#!/usr/bin/env bash
# Из корня проекта с изолированной БД PostgreSQL 17 из инструкции README.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/testing-coverage.sh

server=(
    test_snapshot test_snapshot_read test_snapshot_validation
    test_publish test_versions test_restore test_variant test_grading
    test_result test_player_data test_preview test_preview_session test_preview_attempt
)
shared_server=(auth main tests test_read test_structure test_validation question_conditions)

client=(
    admin/src/Tests/{publication,usePublication,preview}.js
    admin/src/Tests/TestCard/Publications/{helpers,useVersions}.js
    admin/src/Tests/TestCard/Publications/VersionDetails/{helpers,useVersionDetails}.js
    admin/src/Tests/TestCard/Preview/{usePreview,Question/helpers,Result/helpers,Timing/useTimer}.js
)
shared_client=(
    admin/src/Tests/{TestCard/helpers,structure,testResponse,testSave,useTest}.js
    admin/src/Questions/conditions.js
    admin/src/{structure-api,useInfiniteList}.js
)

check_module_coverage "Публикации и предпросмотр" \
    tests/test-builder.test.mjs tests/test-publication.test.mjs tests/test-preview.test.mjs
