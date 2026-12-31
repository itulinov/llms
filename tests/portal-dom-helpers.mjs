// Для проверки обработчиков без браузера достаточно дерева созданных узлов.
// События ввода вызываем явно, изменения читаем через тот же onEdit, что у сессии.
export function nodes(root) {
    return [root, ...root.children.flatMap(nodes)]
}

export function stubDocument(t) {
    globalThis.document = {
        createElement(tag) {
            return {
                tag, children: [],
                get childElementCount() { return this.children.length },
                get options() { return this.children },
                append(...children) {
                    for (const child of children) child.parentElement = this
                    this.children.push(...children)
                },
                replaceChildren(...children) { this.children = children },
                contains(node) { return nodes(this).includes(node) },
                setAttribute(name, value) { this[name] = value },
                focus() { document.activeElement = this },
                showModal() { this.open = true },
                close() { this.open = false },
                querySelector(selector) {
                    if (selector === '[aria-current="step"]') return nodes(this).find(n => n['aria-current'] === 'step')
                    if (selector !== ':enabled') return nodes(this).find(n => n.tag === selector)
                    return nodes(this).find(n => ['button', 'select', 'input', 'textarea'].includes(n.tag) && !n.disabled)
                }
            }
        }
    }
    t.after(() => { delete globalThis.document })
}

export function visibleText(root) {
    return nodes(root).filter(node => !node.hidden && node.textContent).map(node => node.textContent).join('\n')
}
