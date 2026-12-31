import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { server } from './admin-browser-server.mjs'

export async function runPortalBrowser(check) {
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
    let browser
    try {
        browser = await firefox.launch()
        await check(browser, 'http://127.0.0.1:' + server.address().port)
    } finally {
        await browser?.close()
        await new Promise(resolve => server.close(resolve))
    }
}

export function assignmentRow(i, changes = {}) {
    return {
        id: '30000000-0000-4000-8000-' + String(i).padStart(12, '0'),
        test_name: 'Проверка знаний ' + i, version: 4, status: 'assigned', availability: 'available',
        server_time: '2026-12-31T10:00:00Z', assigned_at: '2026-12-30T12:30:00Z',
        available_from: null, due_at: '2027-01-02T14:00:00Z', effective_due_at: null, next_attempt_at: null,
        attempts_started: 0, attempts_remaining: 2, attempts_limit: 2, can_start: true, can_continue: false,
        can_start_next_attempt: false, can_finalize: false, ...changes
    }
}

export function assignmentDetail(item) {
    return {
        ...item, revision: 1,
        instruction: {
            description: 'Описание публикации', instructions: 'Первая строка\n<b>Вторая строка</b>',
            sections_count: 2, questions_count: 7, time_limit_seconds: 180, completion_period_days: null,
            deadline_policy: 'hard', passing_mode: 'percent', passing_percent: 80, passing_points: null,
            require_all_sections: false,
            attempts: {
                limit: item.attempts_limit, allow_after_pass: true, result_policy: 'last',
                interval_seconds: 60, reselect_questions: false
            }
        }
    }
}
