// spov-skills — discovers skills across sibling cloned repositories
// when OpenCode runs at /workspace (or with multiple repositories), and
// prefixes colliding skill IDs with `<repo-dir>:` so no repository's
// skill silently shadows another's.
//
// Written into $HOME/.config/opencode/plugins/ by the entrypoint. It
// imports only node built-ins, matching DL-039.
//
// @decision(DL-263)

import * as fs from "node:fs"
import * as path from "node:path"

const CONFIG = SPOV_SKILLS_CONFIG

const SKILL_SOURCES = [
  ".claude/skills",
  ".agents/skills",
  ".opencode/skill",
  ".opencode/skills",
]

const BUILTIN_IDS = new Set(["opencode", "report", "browser"])

const MAX_DEPTH = 6
const MAX_FILE_BYTES = 64 * 1024
const MAX_TOTAL_BYTES = 512 * 1024
const MAX_ADDED_SKILLS = 150
const WATCH_DEBOUNCE_MS = 250

function isUnder(loc, repoPath) {
  if (!loc || !repoPath) return false
  const cleanLoc = loc.replace(/\/+$/, "")
  const cleanRepo = repoPath.replace(/\/+$/, "")
  return cleanLoc === cleanRepo || cleanLoc.startsWith(cleanRepo + "/")
}

function activeRepos(loc) {
  const repos = Array.isArray(CONFIG?.repos) ? CONFIG.repos : []
  return repos.filter((r) => r && r.dir && r.path && !isUnder(loc, r.path))
}

function unquote(v) {
  const s = v.trim()
  if (s.length >= 2) {
    if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
      return s.slice(1, -1)
    }
  }
  return s
}

function parseBool(v) {
  const s = unquote(v).toLowerCase()
  if (s === "true") return true
  if (s === "false") return false
  return undefined
}

function parseSkillFile(raw, fallbackId) {
  const text = raw.replace(/^\uFEFF/, "")
  let frontmatter = ""
  let body = text

  const emptyFm = text.match(/^---\r?\n---(?:\r?\n|$)/)
  if (emptyFm) {
    body = text.slice(emptyFm[0].length)
  } else {
    const m = text.match(/^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/)
    if (m) {
      frontmatter = m[1]
      body = text.slice(m[0].length)
    }
  }

  let name = ""
  let description = ""
  let disableModel
  let autoInvokeMeta

  if (frontmatter) {
    const lines = frontmatter.split(/\r?\n/)
    let inMetadata = false
    let metaIndent = -1
    let blockKey = ""
    let blockIndent = -1
    const blockLines = []

    const flushBlock = () => {
      if (blockKey === "description" && blockLines.length > 0) {
        description = blockLines.join(" ").trim()
      }
      blockKey = ""
      blockIndent = -1
      blockLines.length = 0
    }

    for (const line of lines) {
      if (blockKey) {
        const indent = line.search(/\S/)
        if (indent === -1) {
          blockLines.push("")
          continue
        }
        if (indent > blockIndent) {
          blockLines.push(line.trim())
          continue
        }
        flushBlock()
      }

      if (!line.trim() || line.trim().startsWith("#")) continue
      const indent = line.search(/\S/)

      if (indent === 0) {
        inMetadata = false
        metaIndent = -1
        const kv = line.match(/^([A-Za-z0-9_-]+)\s*:\s*(.*)$/)
        if (!kv) continue
        const key = kv[1]
        const val = kv[2].trim()
        if (key === "metadata" && val === "") {
          inMetadata = true
          continue
        }
        if ((key === "description") && (val === "|" || val === "|-" || val === ">" || val === ">-")) {
          blockKey = key
          blockIndent = indent
          continue
        }
        if (key === "name") {
          const parsed = unquote(val)
          if (parsed) name = parsed
        } else if (key === "description") {
          description = unquote(val)
        } else if (key === "disable-model-invocation") {
          disableModel = parseBool(val)
        }
      } else if (inMetadata) {
        if (metaIndent === -1) metaIndent = indent
        if (indent < metaIndent) {
          inMetadata = false
          continue
        }
        const kv = line.trim().match(/^(['"]?)([A-Za-z0-9_./-]+)\1\s*:\s*(.*)$/)
        if (!kv) continue
        if (kv[2] === "opencode/autoinvoke") {
          autoInvokeMeta = parseBool(kv[3])
        }
      }
    }
    flushBlock()
  }

  let autoinvoke
  if (autoInvokeMeta !== undefined) {
    autoinvoke = autoInvokeMeta
  } else if (disableModel === true) {
    autoinvoke = false
  }

  return {
    name: name || fallbackId,
    description,
    content: body.replace(/^\r?\n+/, ""),
    autoinvoke,
  }
}

function lstatSafe(p) {
  try {
    return fs.lstatSync(p)
  } catch {
    return null
  }
}

function readSkillSafe(filePath, fallbackId, maxBytes) {
  const st = lstatSafe(filePath)
  if (!st || st.isSymbolicLink() || !st.isFile() || st.size > maxBytes) {
    return null
  }
  try {
    const raw = fs.readFileSync(filePath, "utf8")
    const parsed = parseSkillFile(raw, fallbackId)
    return { ...parsed, path: filePath }
  } catch {
    return null
  }
}

function scanSource(sourceDir, outMap) {
  const rootStat = lstatSafe(sourceDir)
  if (!rootStat || rootStat.isSymbolicLink() || !rootStat.isDirectory()) return

  const walk = (dir, depth) => {
    let entries
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true })
    } catch {
      return
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))
    for (const entry of entries) {
      if (entry.name.startsWith(".") || entry.name === "node_modules") continue
      if (typeof entry.isSymbolicLink === "function" && entry.isSymbolicLink()) continue
      const full = path.join(dir, entry.name)
      const st = lstatSafe(full)
      if (!st || st.isSymbolicLink()) continue

      if (st.isFile()) {
        if (depth === 0 && entry.name.endsWith(".md")) {
          const id = entry.name.slice(0, -3)
          if (!id) continue
          const sk = readSkillSafe(full, id, MAX_FILE_BYTES)
          if (sk) outMap.set(id, sk)
        }
        continue
      }

      if (st.isDirectory()) {
        const skillFile = path.join(full, "SKILL.md")
        const sk = readSkillSafe(skillFile, entry.name, MAX_FILE_BYTES)
        if (sk) {
          outMap.set(entry.name, sk)
          continue
        }
        if (depth < MAX_DEPTH) {
          walk(full, depth + 1)
        }
      }
    }
  }

  walk(sourceDir, 0)
}

// The global folders a skill may come from besides a location's own.
const GLOBAL_SOURCES = [
  ".config/opencode/skills",
  ".config/opencode/skill",
  ".claude/skills",
  ".agents/skills",
  ".opencode/skills",
  ".opencode/skill",
]

// nativeIds names the skills OpenCode finds on its own: those under the
// location and each folder above it, and the global ones. The transform
// can run before OpenCode has added them, so editor.list() alone may
// miss them, and a sibling's skill registered under a bare id that one
// of them also uses would be replaced by it.
function nativeIds(loc) {
  const found = new Map()
  if (loc && path.isAbsolute(loc)) {
    let dir = path.resolve(loc)
    for (;;) {
      for (const rel of SKILL_SOURCES) scanSource(path.join(dir, rel), found)
      const parent = path.dirname(dir)
      if (parent === dir) break
      dir = parent
    }
  }
  const home = process.env.HOME
  if (home && path.isAbsolute(home)) {
    for (const rel of GLOBAL_SOURCES) scanSource(path.join(home, rel), found)
  }
  return new Set(found.keys())
}

function collectAll(repos) {
  const perRepo = []
  const rawCounts = new Map()
  for (const repo of repos) {
    const skills = new Map()
    for (const rel of SKILL_SOURCES) {
      scanSource(path.join(repo.path, rel), skills)
    }
    for (const rawId of skills.keys()) {
      rawCounts.set(rawId, (rawCounts.get(rawId) ?? 0) + 1)
    }
    perRepo.push({ dir: repo.dir, skills })
  }
  return { perRepo, rawCounts }
}

export default {
  id: "spov.skills",
  async setup(ctx) {
    const loc = String(ctx?.location?.directory ?? "")
    const repos = activeRepos(loc)
    if (repos.length === 0) return

    try {
      await ctx.skill.transform((editor) => {
        const existing = editor.list()
        const taken = new Set(BUILTIN_IDS)
        for (const s of existing) {
          if (s?.id) taken.add(s.id)
        }
        for (const id of nativeIds(loc)) taken.add(id)
        const { perRepo, rawCounts } = collectAll(repos)
        let addedCount = 0
        let addedBytes = 0

        for (const repo of perRepo) {
          for (const [rawId, sk] of repo.skills) {
            if (addedCount >= MAX_ADDED_SKILLS) return
            const clash = taken.has(rawId) || (rawCounts.get(rawId) ?? 0) > 1
            const id = clash ? `${repo.dir}:${rawId}` : rawId
            const name = clash ? `${repo.dir}:${sk.name}` : sk.name
            if (taken.has(id)) continue

            const bytes = Buffer.byteLength(sk.content, "utf8") + Buffer.byteLength(sk.description, "utf8")
            if (addedBytes + bytes > MAX_TOTAL_BYTES) continue

            const item = { id, name, path: sk.path, content: sk.content }
            if (sk.description) item.description = sk.description
            if (sk.autoinvoke !== undefined) item.autoinvoke = sk.autoinvoke
            editor.add(item)
            taken.add(id)
            addedCount++
            addedBytes += bytes
          }
        }
      })
    } catch {
      return
    }

    const watchers = []
    let timer = null
    const scheduleReload = () => {
      if (timer) clearTimeout(timer)
      timer = setTimeout(() => {
        timer = null
        try {
          void ctx.skill.reload()
        } catch {}
      }, WATCH_DEBOUNCE_MS)
      if (typeof timer?.unref === "function") timer.unref()
    }

    for (const repo of repos) {
      for (const rel of SKILL_SOURCES) {
        const dir = path.join(repo.path, rel)
        const st = lstatSafe(dir)
        if (!st || st.isSymbolicLink() || !st.isDirectory()) continue
        try {
          const w = fs.watch(dir, { recursive: true }, scheduleReload)
          watchers.push(w)
        } catch {}
      }
    }

    return () => {
      if (timer) clearTimeout(timer)
      for (const w of watchers) {
        try {
          w.close()
        } catch {}
      }
    }
  },
}
