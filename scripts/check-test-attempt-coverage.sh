#!/usr/bin/env bash
# У постоянных прохождений пока есть только серверная часть.
set -euo pipefail

server=(
    test_attempt_data test_attempt_variant test_attempt_store test_attempt_command
    test_attempt_start test_attempt_state test_attempt_answer test_attempt_finish
    test_attempt_assignment test_attempt_timeout test_attempt_upgrade
)
shared_server=(
    test_attempt test_attempt_time test_attempt_result test_player_data
    test_snapshot test_versions test_variant test_grading test_result
)
client=()
shared_client=()

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_server_coverage "Попытки прохождения"
fi
