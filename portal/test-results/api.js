import { requestAssignment } from '../test-player/api.js';
import { isUUID } from '../test-player/response.js';
import { checkResult, checkAttempts, checkReview } from './response.js';

export const resultPageSize = 50;

function failure(status, data) {
  const messages = {
    400: 'Проверьте параметры запроса результата.',
    401: 'Войдите в систему.',
    403: 'Нет доступа к тестированию.',
    404: 'Результат недоступен.'
  };
  const message = status === 500 && data?.error === 'test_result_invalid_data'
    ? 'Не удалось прочитать результат теста. Обратитесь к администратору.'
    : messages[status] ?? 'Не удалось загрузить результат. Повторите запрос.';
  return Object.assign(new Error(message), { status });
}

function path(id) {
  if (!isUUID(id)) throw new RangeError('Неверный идентификатор назначения.');
  return '/' + id.toLowerCase() + '/result';
}

export async function readResult(id, signal) {
  const result = await requestAssignment(path(id), signal, { failure });
  checkResult(result);
  return result;
}

function pageQuery(limit, offset) {
  if (!Number.isInteger(limit) || limit < 1 || limit > 100 || !Number.isSafeInteger(offset) || offset < 0) {
    throw new RangeError('Неверные параметры страницы результата.');
  }
  return new URLSearchParams({ limit, offset });
}

export async function readAttempts({ id, summary, limit = resultPageSize, offset = 0 }, signal) {
  if (!summary) throw new RangeError('История попыток недоступна.');
  const query = pageQuery(limit, offset);
  const page = await requestAssignment(path(id) + '/attempts?' + query, signal, { failure });
  checkAttempts(page, { summary, limit, offset });
  return page;
}

export async function readReview({ id, summary, limit = resultPageSize, offset = 0, sectionId = null }, signal) {
  if (summary?.can_review !== true) throw new RangeError('Разбор недоступен.');
  const query = pageQuery(limit, offset);
  if (sectionId !== null) {
    if (!isUUID(sectionId)) throw new RangeError('Неверный идентификатор раздела.');
    sectionId = sectionId.toLowerCase();
    if (summary.sections.length && !summary.sections.some(row => row.section_id.toLowerCase() === sectionId)) {
      throw new RangeError('Раздел отсутствует в результате.');
    }
    query.set('section_id', sectionId);
  }
  const page = await requestAssignment(path(id) + '/review?' + query, signal, { failure });
  checkReview(page, { summary, limit, offset, sectionId });
  return page;
}
