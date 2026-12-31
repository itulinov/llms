#!/usr/bin/env bash
# Назначения тестов проверяем отдельно от прохождений и кадровых назначений.
set -euo pipefail

server=(
    test_assignments test_assignment_options test_assignment_create test_assignment_data test_assignment_validation
    test_assignment_operation test_assignment_store test_assignment_recipients test_assignment_bulk test_assignment_schedule
    test_assignment_cancel test_assignment_history test_assignment_read test_assignment_self
)
shared_server=(
    main auth portal questions tests search test_versions test_snapshot
    test_attempt test_attempt_data test_attempt_store test_attempt_start
    test_attempt_state test_attempt_assignment test_attempt_time
)
client=(
    portal/self-assignment.js
    admin/src/TestAssignments/{helpers,dates,validation,assignmentApi,assignmentResponse,useTestAssignment}.js
    admin/src/TestAssignments/AssignmentCard/{helpers,publications}.js
    admin/src/TestAssignments/AssignmentFilters/helpers.js
    admin/src/TestAssignments/RelatedAssignments/{useAssignmentLinks,useRelatedAssignments}.js
    admin/src/TestAssignments/BulkAssignment/{helpers,bulkApi,useBulkAssignment}.js
    admin/src/TestAssignments/RecipientPicker/{helpers,useRecipientPicker}.js
    admin/src/TestAssignments/RecipientPreview/helpers.js
)
shared_client=(
    admin/src/AdminWorkspace/{helpers,useAdminWorkspace,RecordTable/RecordRow/helpers}.js
    admin/src/useInfiniteList.js
    admin/src/EntityLookup/useEntityLookup.js
    admin/src/{structure-api,App/useCardSession,RecordCard/useCardError}.js
    admin/src/Questions/answers.js
    admin/src/Tests/{numbers,testResponse,useTest,TestCard/helpers}.js
)

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Назначения тестов" tests/test-assignments.test.mjs \
        tests/questions.test.mjs tests/test-builder.test.mjs \
        tests/test-publication.test.mjs tests/test-preview.test.mjs
fi
