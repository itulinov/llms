import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, resolve } from 'node:path'

const admin = resolve(import.meta.dirname, '../admin/dist')
const portal = resolve(import.meta.dirname, '../portal')
const types = {
    '.js': 'application/javascript',
    '.css': 'text/css',
    '.html': 'text/html'
}
export const server = createServer(async (req, res) => {
    try {
        let { pathname } = new URL(req.url, 'http://localhost')
        const root = pathname.startsWith('/portal/') ? portal : admin
        if (root === portal) pathname = pathname.slice('/portal'.length)
        const path = pathname === '/' ? 'index.html' : '.' + pathname
        const file = resolve(root, path)
        if (!file.startsWith(root + '/')) {
            throw new Error('Путь за пределами каталога статики')
        }
        const type = types[extname(file)] || 'application/octet-stream'
        res.setHeader('Content-Type', type)
        res.end(await readFile(file))
    } catch {
        res.writeHead(404).end()
    }
})
