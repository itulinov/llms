#!/usr/bin/env bash
# Общий движок проверяем отдельно от публичного контракта Portal.
set -euo pipefail

server=(test_portal_player_data test_portal_player_read test_portal_player)
shared_server=(
    main auth portal employees
    test_assignment_read test_assignment_self test_assignment_validation
    test_attempt_store test_attempt_state test_attempt_command
    test_versions test_snapshot test_grading test_player_data test_data question_data
)
client=(
    portal/test-player/{api,response,session,assignments,introduction}.js
    portal/test-player/{answers,question,navigation,player,timers,completion}.js
)
shared_client=(portal/app.js portal/self-assignment.js)

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Проигрыватель Portal" tests/test-player.test.mjs tests/test-assignments.test.mjs
fi
