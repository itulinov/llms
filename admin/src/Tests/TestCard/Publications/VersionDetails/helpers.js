import { getQuestionTypeLabels } from '../../../../Questions/helpers.js'
import {
    defaultAttempts,
    getDeadlinePolicies,
    getResultPolicies,
    getTestStatusLabels
} from '../../../helpers.js'
import { getEffectiveNavigation, getSelectionModes } from '../../../sections.js'
import { getSavedThresholdByMode } from '../../../summary.js'
import {
    getNavigationTextBySettings
} from '../../SectionSettings/Navigation/helpers.js'
import { formatVersionDate } from '../helpers.js'

function decimal(value) {
    const number = String(value)
    return number.replace('.', ',')
}

function formatScale(scale) {
    if (!scale.enabled) {
        return 'Отключена'
    }
    const boundaries = scale.boundaries.map(row => {
        const start = decimal(row.percent)
        return 'От ' + start + ' % — ' + row.grade
    })
    return boundaries.join('\n')
}

function getPolicyByCode(code) {
    const policies = getDeadlinePolicies()
    if (code === policies.soft) {
        return 'После запуска действует только таймер'
    }

    if (code === policies.require_full_time) {
        return 'Для запуска требуется полное время до конца срока'
    }

    return 'Завершение по таймеру или сроку, что наступит раньше'
}

function commonFields(row, section = false) {
    const passing = getSavedThresholdByMode(row, section)
    const seconds = row.time_limit_seconds
    const duration = seconds === null ? 'Без ограничения' : seconds + ' с'
    return [
        ['Код', row.code || '—'],
        ['Проходной балл', passing],
        ['Длительность', duration]
    ]
}

export function getVersionFields(record) {
    const date = formatVersionDate(record.published_at)
    const statuses = getTestStatusLabels()
    const access = record.access_mode === 'open' ? 'Открытый' : 'По назначению'
    const fields = commonFields(record)
    const settings = record.settings
    const scale = formatScale(settings.grading_scale)
    const all = settings.require_all_sections ? 'Да' : 'Нет'
    return [
        ['Дата публикации', date],
        ['Автор', record.published_by_login],
        ['Редакция теста', record.source_revision],
        ['Восстановлена из версии', record.restored_from_version ?? '—'],
        ...fields,
        ['Статус', statuses[record.status]],
        ['Доступ', access],
        ['Пройти все разделы', all],
        ['Шкала', scale]
    ]
}

function enabledLabels(flags, labels) {
    const names = Object.keys(labels)
    const enabled = names.filter(name => flags[name])
    const values = enabled.map(name => labels[name])
    return values.join(', ') || 'Нет'
}

function getAttemptFields(settings) {
    const rules = settings.attempts ?? defaultAttempts()
    const policies = getResultPolicies()
    const result = rules.result_policy === policies.last
        ? 'Последняя попытка'
        : 'Лучшая попытка'
    const improve = rules.allow_after_pass ? 'Да' : 'Нет'
    const reselect = rules.reselect_questions ? 'Да' : 'Нет'
    return [
        ['Попыток прохождения', rules.limit],
        ['Улучшение результата', improve],
        ['Интервал между попытками', rules.interval_seconds + ' с'],
        ['Засчитываемый результат', result],
        ['Повторная выборка вопросов', reselect]
    ]
}

function getMapBySettings(navigation, parent, current) {
    const map = navigation.show_question_map
    if (map != null) {
        return map ? 'Видна' : 'Скрыта'
    }

    if (!parent) {
        return 'Автоматически по режиму навигации'
    }

    const visibility = current.show_question_map ? 'Видна' : 'Скрыта'
    const source = parent.show_question_map == null
        ? ' (автоматически)'
        : ' (как в тесте)'
    return visibility + source
}

export function getSettingsFields(record) {
    const settings = record.settings
    const attempts = getAttemptFields(settings)
    const policy = getPolicyByCode(settings.deadline_policy)
    const navigation = getNavigationTextBySettings(settings.navigation)
    const map = getMapBySettings(settings.navigation)
    const display = enabledLabels(settings.display, {
        show_section_name: 'название раздела',
        show_question_number: 'номер вопроса',
        show_progress: 'прогресс',
        show_timer: 'таймер'
    })
    const results = enabledLabels(settings.results, {
        show_points: 'баллы', show_percent: 'процент', show_grade: 'оценка',
        show_correct_answers: 'правильные ответы', show_feedback: 'обратная связь'
    })
    return [
        ...attempts,
        ['Срок прохождения (дн.)', record.completion_period_days ?? '—'],
        ['Срок действия результата (дн.)', record.result_validity_days ?? '—'],
        ['Политика времени', policy],
        ['Навигация', navigation],
        ['Карта вопросов', map],
        ['Отображение', display],
        ['Показ результата', settings.results.show_result ? 'Да' : 'Нет'],
        ['Состав результата', results],
        ['Описание', settings.description || '—'],
        ['Инструкции', settings.instructions || '—'],
        ['После завершения', settings.completion_message || '—']
    ]
}

export function getSectionFields(section, parent) {
    const settings = section.settings
    const current = getEffectiveNavigation(parent, settings.navigation)
    const navigation = getNavigationTextBySettings(current)
    const map = getMapBySettings(settings.navigation, parent, current)
    const fields = commonFields(section, true)
    const modes = getSelectionModes()
    const selection = section.selection_mode === modes.all
        ? 'Все вопросы'
        : 'Случайная выборка — ' + section.selection_count
    const order = section.order_mode === modes.random
        ? 'Случайный'
        : 'Последовательный'
    return [
        ...fields,
        ['Выбор вопросов', selection],
        ['Порядок вопросов', order],
        ['Навигация', navigation],
        ['Карта вопросов', map],
        ['Инструкции', settings.instructions || '—']
    ]
}

function getLimitSourceByItem(item) {
    const inherited = item.default_max_answer_attempts
    if (inherited === undefined) {
        return 'По правилам версии'
    }

    if (item.max_answer_attempts == null) {
        return 'Банк вопросов'
    }

    return 'Тест (в банке — ' + inherited + ')'
}

export function getQuestionFields(item) {
    const types = getQuestionTypeLabels()
    const points = decimal(item.effective_points)
    const source = item.points_source === 'test' ? 'Тест' : 'Банк вопросов'
    const limitSource = getLimitSourceByItem(item)
    return [
        ['Код', item.question_code || '—'],
        ['Тип', types[item.question_type]],
        ['Редакция вопроса', item.question_revision],
        ['Обязательный', item.is_required ? 'Да' : 'Нет'],
        ['Баллы', points],
        ['Источник баллов', source],
        ['Попыток ответа', item.effective_max_answer_attempts ?? 1],
        ['Источник лимита', limitSource]
    ]
}
