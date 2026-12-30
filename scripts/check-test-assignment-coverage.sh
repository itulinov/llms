#!/usr/bin/env bash
# Назначения тестов проверяем отдельно от прохождений и кадровых назначений.
set -euo pipefail

server=(
    test_assignments test_assignment_create test_assignment_data test_assignment_validation
    test_assignment_operation test_assignment_store test_assignment_recipients test_assignment_bulk test_assignment_schedule
    test_assignment_cancel test_assignment_history test_assignment_read test_assignment_self
)
shared_server=(
    auth portal questions tests search test_versions test_snapshot test_attempt_data
    test_attempt_store test_attempt_start test_attempt_assignment test_attempt_time
)
client=()
shared_client=()

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_server_coverage "Назначения тестов"
fi
