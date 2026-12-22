import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAnswerNumber } from '../admin/src/Questions/answers.js'

test('Числовой эталон сохраняет точную десятичную запись в JSON', () => {
    const cases = [
        ['', 'null'],
        ['   ', 'null'],
        ['0', '0'],
        ['-0,000000', '0'],
        ['  0000,500000  ', '0.5'],
        ['0.000001', '0.000001'],
        ['-0.123456', '-0.123456'],
        ['999999999,999999', '999999999.999999'],
        ['-999999999.999999', '-999999999.999999'],
        ['1.2345678e1', '12.345678'],
        ['999999999999999E-6', '999999999.999999'],
        ['-1e-6', '-0.000001']
    ]
    for (const [source, expected] of cases) {
        const number = parseAnswerNumber(source, 'value')
        const serialized = JSON.stringify(number)
        assert.equal(serialized, expected, source)
        if (!expected.startsWith('-')) {
            const tolerance = parseAnswerNumber(source, 'tolerance')
            assert.equal(tolerance, number, source)
        }
    }
})

test('Ошибки числа обнаруживаются до округления исходной строки', () => {
    const invalid = [
        '-1000000000', '1000000000', '-999999999.9999991',
        '999999999.99999901', '0.0000001', '0.5000000', '1e-7', '1e9',
        '1e9999999999', '1e-9999999999', '1.2.3', '1,2.3', '0x10', '1 2',
        'NaN', 'Infinity', '.', '-', ',', '1e', 'e1'
    ]
    for (const source of invalid) {
        assert.throws(() => parseAnswerNumber(source), RangeError, source)
    }
    const negative = () => parseAnswerNumber('-0,000001', 'tolerance')
    assert.throws(negative, /Допуск/)
})
