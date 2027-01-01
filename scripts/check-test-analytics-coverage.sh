#!/usr/bin/env bash
# До появления клиента аналитики проверяется отдельный порог Go.
set -euo pipefail

server=(
    test_analytics test_analytics_assignments test_analytics_attempts test_analytics_data
    test_analytics_details test_analytics_detail_sources test_analytics_distribution test_analytics_events
    test_analytics_groups test_analytics_options test_analytics_periods test_analytics_query
    test_analytics_questions test_analytics_results test_analytics_sections test_analytics_summary test_analytics_validation
)
shared_server=(
    main auth employees questions question_data test_data test_validation
    test_assignment_data test_assignment_validation test_attempt_data
    test_assignment_store test_assignment_read test_attempt_assignment test_player_data test_results_read
    test_results_attempts test_results_protocol test_results_events test_attempt_variant test_versions test_snapshot test_grading test_variant
)
client=()
shared_client=()

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_server_coverage "Аналитика тестирования"
fi
