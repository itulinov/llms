#!/usr/bin/env bash
# Результаты Admin и Portal образуют один модуль. Расчёт баллов
# test_result.go остаётся в составе публикаций и предпросмотра.
set -euo pipefail

server=(
    test_results test_results_data test_results_validation test_results_read
    test_results_attempts test_results_protocol test_results_events test_results_invalidate
    test_portal_results test_portal_results_data
)
shared_server=(
    main auth portal search
    test_assignment_data test_assignment_history test_assignment_operation
    test_assignment_store test_assignment_validation test_assignment_read
    test_attempt_data test_attempt_variant test_attempt_store test_attempt_state
    test_attempt_assignment test_attempt_result test_versions test_snapshot
    test_grading test_result test_player_data test_portal_player_data
)
client=(
    admin/src/TestResults/{helpers,protocolResponse,resultApi,resultResponse,useResultDetails,useTestResult}.js
    admin/src/TestResults/{RelatedResults/useResultLinks,ResultFilters/helpers,ResultCard/helpers}.js
    admin/src/TestResults/ResultCard/{Attempts,General,Invalidation,Sections,Protocol}/helpers.js
    admin/src/TestResults/ResultCard/Protocol/{AnswerHistory,Question,Question/Options}/helpers.js
    portal/test-results/{answers,api,attempts,response,result,review,session}.js
)
shared_client=(
    admin/src/AdminWorkspace/{helpers,useAdminWorkspace,RecordDialog/helpers,RecordTable/RecordRow/helpers}.js
    admin/src/AdminWorkspace/RelatedRecords/{useRelatedLinks,useRelatedTable}.js
    admin/src/{App/useCardSession,RecordCard/useCardError,structure-api,useInfiniteList}.js
    admin/src/Questions/{answers,conditions}.js
    admin/src/TestAssignments/{dates,validation,AssignmentCard/helpers,AssignmentFilters/helpers}.js
    admin/src/TestAssignments/RelatedAssignments/{useAssignmentLinks,useRelatedAssignments}.js
    admin/src/Tests/{numbers,testResponse,useTest,TestCard/helpers,TestCard/Preview/Result/helpers}.js
    portal/app.js
    portal/test-player/{api,response,assignments,completion,player}.js
)

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Результаты тестирования" tests/test-results.test.mjs \
        tests/test-player.test.mjs tests/test-assignments.test.mjs \
        tests/test-builder.test.mjs tests/test-preview.test.mjs
fi
