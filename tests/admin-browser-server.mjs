import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, resolve } from 'node:path'

const root = resolve(import.meta.dirname, '../admin/dist')
const types = {
    '.js': 'application/javascript',
    '.css': 'text/css',
    '.html': 'text/html'
}
export const server = createServer(async (req, res) => {
    try {
        const { pathname } = new URL(req.url, 'http://localhost')
        const path = pathname === '/' ? 'index.html' : '.' + pathname
        const file = resolve(root, path)
        if (!file.startsWith(root + '/')) {
            throw new Error('Путь за пределами admin/dist')
        }
        const type = types[extname(file)] || 'application/octet-stream'
        res.setHeader('Content-Type', type)
        res.end(await readFile(file))
    } catch {
        res.writeHead(404).end()
    }
})
