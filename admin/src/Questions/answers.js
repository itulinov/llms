// Проверяем исходную строку до Number. Для сравнения достаточно знака
// и цифр целого количества миллионных долей без ведущих нулей.
function getMillionths(source) {
    const pattern = /^([+-]?)(\d*)(?:[.,](\d*))?(?:[eE]([+-]?\d+))?$/
    const parts = pattern.exec(source)
    if (!parts || (!parts[2] && !parts[3])) {
        throw new RangeError('Введите число')
    }

    const [, sign, whole, fraction = '', exponent = '0'] = parts
    const power = Number.parseInt(exponent, 10)
    const shift = 6 + power - fraction.length
    const mantissa = whole + fraction
    const digits = mantissa.replace(/^0+/, '')
    if (shift < 0 || !Number.isSafeInteger(power)) {
        throw new RangeError('Допустимо не более 6 знаков после запятой')
    }
    if (!digits) {
        return '0'
    }
    if (digits.length + shift > 15) {
        throw new RangeError('Модуль числа не должен превышать 999999999,999999')
    }

    const zeros = '0'.repeat(shift)
    const prefix = sign === '-' ? '-' : ''
    return prefix + digits + zeros
}

export function parseAnswerNumber(input, field = 'value') {
    const source = input.trim()
    if (!source) {
        return null
    }

    const units = getMillionths(source)
    if (field === 'tolerance' && units.startsWith('-')) {
        throw new RangeError('Допуск не может быть отрицательным')
    }

    const decimal = source.replace(',', '.')
    const value = Number(decimal)
    const serialized = JSON.stringify(value)
    const savedUnits = getMillionths(serialized)
    if (savedUnits !== units) {
        throw new RangeError('Невозможно сохранить число без округления')
    }
    return value === 0 ? 0 : value
}
