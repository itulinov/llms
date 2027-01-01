#!/usr/bin/env bash
# Общие средства чтения и проверки Admin не входят в порог аналитики.
set -euo pipefail

required_go_groups=(
    TestPostgresSessions/TestAnalytics
    TestPostgresSessions/TestAnalytics/{Fixtures,Legacy,Query,Assignments,Results,Groups,Options,Periods,Summary}
    TestPostgresSessions/TestAnalytics/{Attempts,Sections,Questions,Distribution,Events,Details,Security,Concurrency,Locks,README}
    TestPostgresSessions/TestAnalytics/Export/{CSV,XLSX,PDF,Session,Limits}
)
server=(
    test_analytics test_analytics_assignments test_analytics_attempts test_analytics_data
    test_analytics_details test_analytics_detail_sources test_analytics_distribution test_analytics_events
    test_analytics_export test_analytics_csv test_analytics_xlsx
    test_analytics_pdf test_analytics_pdf_layout test_analytics_pdf_labels
    test_analytics_groups test_analytics_options test_analytics_periods test_analytics_query
    test_analytics_questions test_analytics_results test_analytics_sections test_analytics_summary test_analytics_validation
)
shared_server=(
    main auth store employees questions question_data question_validation question_conditions
    test_data test_validation test_threshold test_publish test_versions test_snapshot test_snapshot_validation
    test_assignment_data test_assignment_validation test_assignment_store test_assignment_read
    test_attempt_data test_attempt_store test_attempt_variant test_attempt_assignment test_attempt_time
    test_player_data test_grading test_variant test_result
    test_results_data test_results_read test_results_attempts test_results_protocol test_results_events
)
client=(
    admin/src/TestAnalytics/{analyticsApi,analyticsResponse,helpers,useTestAnalytics}.js
    admin/src/TestAnalytics/{Details/helpers,useAnalyticsDetails}.js
    admin/src/TestAnalytics/{exportApi,Export/helpers,Export/useAnalyticsExport}.js
    admin/src/TestAnalytics/Filters/{fields,helpers,period}.js
    admin/src/TestAnalytics/Metric/{helpers,labels}.js
    admin/src/TestAnalytics/Reports/{columns,groups,helpers}.js
    admin/src/TestAnalytics/{Questions,Distribution,Periods}/helpers.js
    admin/src/TestAnalytics/Dashboard/helpers.js
    admin/src/TestAnalytics/Charts/{helpers,geometry}.js
)
shared_client=(
    admin/src/AdminWorkspace/{helpers,useAdminWorkspace}.js admin/src/useInfiniteList.js
    admin/src/AdminWorkspace/RecordDialog/{helpers,useRecordDialog}.js
    admin/src/TestResults/{resultApi,resultResponse,protocolResponse,useResultDetails,useTestResult}.js
    admin/src/TestResults/{helpers,ResultCard/helpers,ResultCard/Protocol/helpers,ResultCard/Sections/helpers}.js
    admin/src/{App/useCardSession,RecordCard/useCardError,structure-api}.js
    admin/src/TestAssignments/{AssignmentCard/helpers,dates,helpers,validation}.js
    admin/src/Questions/{answers,conditions,helpers}.js
    admin/src/Tests/{gradingScale,helpers,numbers,sections,structure,summary,testResponse}.js
)

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    cd "$(dirname "$0")/.."
    source scripts/testing-coverage.sh
    check_module_coverage "Аналитика тестирования" tests/test-analytics.test.mjs
fi
