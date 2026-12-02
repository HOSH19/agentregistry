// Minimal POSIX ustar writer (regular files only, no dependencies). Used to
// pack an agent project folder into the tar the registry's image-build API
// expects. Entries are read one at a time so only the packed Blob parts (which
// the browser may spill to disk) are retained.

const BLOCK_SIZE = 512
const NAME_MAX_BYTES = 100
const PREFIX_MAX_BYTES = 155
/** Longest path (in UTF-8 bytes) ustar can represent via name + prefix. */
export const TAR_MAX_PATH_BYTES = 255
/** Largest file size the 11-digit octal ustar size field can hold. */
export const TAR_MAX_FILE_BYTES = 0o77777777777

const encoder = new TextEncoder()

export interface TarEntry {
  /** Forward-slash relative path, e.g. "src/main.py". */
  path: string
  /** Exact size in bytes; `read()` must return exactly this many bytes. */
  size: number
  read(): Promise<ArrayBuffer>
}

export interface CreateTarOptions {
  /** Modification time (seconds since epoch) for all entries. Defaults to now. */
  mtime?: number
}

function byteLength(s: string): number {
  return encoder.encode(s).length
}

/**
 * Splits a path into the ustar `prefix` and `name` fields. Paths of up to 100
 * bytes go in `name` alone; longer ones are split at a "/" so that name <= 100
 * and prefix <= 155 bytes. Throws for paths that cannot be represented.
 */
export function splitTarPath(path: string): { prefix: string; name: string } {
  if (!path) throw new Error("tar: empty path")
  if (path.startsWith("/") || path.endsWith("/") || path.split("/").some((seg) => seg === "" || seg === "." || seg === "..")) {
    throw new Error(`tar: invalid path "${path}"`)
  }
  if (path.includes("\0")) throw new Error("tar: path contains a NUL byte")
  const total = byteLength(path)
  if (total <= NAME_MAX_BYTES) return { prefix: "", name: path }
  if (total > TAR_MAX_PATH_BYTES) {
    throw new Error(`tar: path is too long (${total} bytes, max ${TAR_MAX_PATH_BYTES}): ${path}`)
  }
  for (let i = 0; i < path.length; i++) {
    if (path[i] !== "/") continue
    const prefix = path.slice(0, i)
    const name = path.slice(i + 1)
    if (byteLength(name) > NAME_MAX_BYTES) continue
    if (byteLength(prefix) > PREFIX_MAX_BYTES) break
    return { prefix, name }
  }
  throw new Error(`tar: path cannot be split into a ustar name and prefix: ${path}`)
}

function writeOctal(buf: Uint8Array, offset: number, length: number, value: number): void {
  const digits = value.toString(8).padStart(length - 1, "0")
  if (digits.length > length - 1) throw new Error(`tar: value ${value} does not fit in ${length - 1} octal digits`)
  buf.set(encoder.encode(digits), offset) // trailing byte stays NUL
}

/** Builds the 512-byte ustar header of a regular file. */
export function buildTarHeader(path: string, size: number, mtime: number): Uint8Array {
  if (!Number.isInteger(size) || size < 0 || size > TAR_MAX_FILE_BYTES) {
    throw new Error(`tar: unsupported file size ${size} for ${path}`)
  }
  const { prefix, name } = splitTarPath(path)
  const h = new Uint8Array(BLOCK_SIZE)
  h.set(encoder.encode(name), 0) //                         name     [0,100)
  writeOctal(h, 100, 8, 0o644) //                           mode     [100,108)
  writeOctal(h, 108, 8, 0) //                               uid      [108,116)
  writeOctal(h, 116, 8, 0) //                               gid      [116,124)
  writeOctal(h, 124, 12, size) //                           size     [124,136)
  writeOctal(h, 136, 12, Math.max(0, Math.floor(mtime))) // mtime    [136,148)
  h.fill(0x20, 148, 156) //                                 chksum   [148,156) spaces while summing
  h[156] = 0x30 //                                          typeflag '0' = regular file
  h.set(encoder.encode("ustar"), 257) //                    magic    "ustar\0"
  h.set(encoder.encode("00"), 263) //                       version  "00"
  h.set(encoder.encode(prefix), 345) //                     prefix   [345,500)

  let sum = 0
  for (const b of h) sum += b
  h.set(encoder.encode(sum.toString(8).padStart(6, "0")), 148)
  h[154] = 0
  h[155] = 0x20
  return h
}

/**
 * Packs the entries into a tar Blob (`application/x-tar`): per file a 512-byte
 * header, the content padded to a multiple of 512, and finally two zero blocks.
 * Throws if a path is unrepresentable or a file's content length differs from
 * its declared size (e.g. it changed after it was listed).
 */
export async function createTar(
  entries: Iterable<TarEntry> | AsyncIterable<TarEntry>,
  options: CreateTarOptions = {}
): Promise<Blob> {
  const mtime = options.mtime ?? Math.floor(Date.now() / 1000)
  const parts: BlobPart[] = []
  for await (const entry of entries) {
    const header = buildTarHeader(entry.path, entry.size, mtime)
    const data = await entry.read()
    if (data.byteLength !== entry.size) {
      throw new Error(`${entry.path} changed while packing (expected ${entry.size} bytes, read ${data.byteLength})`)
    }
    parts.push(header as BlobPart, data)
    const padding = (BLOCK_SIZE - (entry.size % BLOCK_SIZE)) % BLOCK_SIZE
    if (padding > 0) parts.push(new Uint8Array(padding) as BlobPart)
  }
  parts.push(new Uint8Array(BLOCK_SIZE * 2) as BlobPart)
  return new Blob(parts, { type: "application/x-tar" })
}
