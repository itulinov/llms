import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtempSync, rmSync } from 'node:fs'
import { cpus, tmpdir, totalmem } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { runAnalyticsLoad } from './admin-e2e.mjs'

// Общая проверка Compose, меток тома и порта с E2E. Работает без Firefox.
// При сбое дочернего процесса удаляем и временные XML, и саму БД.
await runAnalyticsLoad(async (url, config) => {
    const cpu = config.NanoCpus / 1e9 || config.CpuQuota / config.CpuPeriod
    console.log('Хост', cpus()[0].model, cpus().length, 'CPU, память', totalmem(),
        'лимиты PostgreSQL', cpu > 0 ? cpu : 'host', 'CPU, память', config.Memory || 'host')
    const dir = mkdtempSync(join(tmpdir(), 'llms-load-'))
    const plans = mkdtempSync(join(tmpdir(), 'llms-plans-'))
    console.log('Планы EXPLAIN (ANALYZE, BUFFERS)', plans)
    try {
        await check('TestAnalyticsLoadData', url, dir, plans)
        await check('TestAnalyticsPerformance', url, dir, plans)
    } finally {
        rmSync(dir, { recursive: true, force: true })
    }
})

async function check(name, url, dir, plans) {
    const args = ['test', '-count=1', '-timeout=50m', '-v', '-run', '^' + name + '$', '.']
    const child = spawn('go', args, {
        cwd: join(import.meta.dirname, '../api'),
        env: {
            ...process.env, TMPDIR: dir, LMS_ANALYTICS_LOAD_URL: url,
            LMS_ANALYTICS_PLANS: plans, GOMAXPROCS: '4'
        },
        stdio: ['ignore', 'pipe', 'inherit'], timeout: 51 * 60 * 1000
    })
    let passed = false
    const cleanup = () => {
        child.kill()
        rmSync(dir, { recursive: true, force: true })
    }
    process.once('exit', cleanup)
    try {
        const lines = createInterface({ input: child.stdout })
        lines.on('line', line => {
            console.log(line)
            if (line.startsWith('--- PASS: ' + name + ' (')) passed = true
        })
        const [code] = await once(child, 'close')
        assert.equal(code, 0, 'Нагрузочная проверка завершилась ошибкой')
        assert.ok(passed, 'Нагрузочная проверка пропущена')
    } finally {
        process.off('exit', cleanup)
    }
}
