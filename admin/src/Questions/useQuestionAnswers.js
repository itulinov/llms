import { useLayoutEffect, useRef } from 'react'
import { addAnswer, changeAnswer, moveAnswer, removeAnswer } from './answers.js'
import { getOperatorPrompt } from './conditions.js'

export function useQuestionAnswers(card, updateData) {
    const { type, data } = card
    const { answers } = data
    const list = useRef(null)
    const addButton = useRef(null)
    const pendingFocus = useRef(null)

    useLayoutEffect(() => {
        const index = pendingFocus.current
        if (index === null) {
            return
        }
        pendingFocus.current = null
        const row = list.current.children[index]
        const input = row?.querySelector('textarea, input[type="text"]')
        const target = input ?? addButton.current
        target.focus()
    }, [answers])

    function add() {
        const next = addAnswer(type, answers)
        pendingFocus.current = answers.length
        updateData({ answers: next })
    }

    function remove(index) {
        const next = removeAnswer(type, answers, index)
        pendingFocus.current = Math.min(index, next.length - 1)
        updateData({ answers: next })
    }

    function move(index, direction) {
        const next = moveAnswer(type, answers, index, direction)
        pendingFocus.current = index + direction
        updateData({ answers: next })
    }

    function change(index, event) {
        const { name, checked, value } = event.target
        const input = name === 'is_correct' ? checked : value
        const prompt = name === 'operator'
            ? getOperatorPrompt(answers[index], input)
            : null
        const next = changeAnswer(type, answers, index, name, input)
        updateData({ answers: next }, prompt, event.currentTarget)
    }

    return { list, addButton, add, remove, move, change }
}
