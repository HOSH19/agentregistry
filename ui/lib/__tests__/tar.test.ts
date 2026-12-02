import { describe, expect, it } from "vitest"
import { buildTarHeader, createTar, splitTarPath, type TarEntry } from "@/lib/tar"

const dec = new TextDecoder()
const enc = new TextEncoder()

function cstr(buf: Uint8Array, start: number, len: number): string {
  const slice = buf.subarray(start, start + len)
  const nul = slice.indexOf(0)
  return dec.decode(nul === -1 ? slice : slice.subarray(0, nul))
}

function entry(path: string, content: string | Uint8Array): TarEntry {
  const bytes = typeof content === "string" ? enc.encode(content) : content
  return {
    path,
    size: bytes.length,
    read: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer,
  }
}

/** Tiny reference ustar parser: independently verifies checksums and framing. */
function parseTar(buf: Uint8Array) {
  const out: { path: string; mode: string; size: number; mtime: number; typeflag: string; data: Uint8Array }[] = []
  let off = 0
  while (off + 512 <= buf.length) {
    const h = buf.subarray(off, off + 512)
    if (h.every((b) => b === 0)) {
      // End of archive: this and the following block must both be zero.
      expect(buf.length - off).toBe(1024)
      expect(buf.subarray(off).every((b) => b === 0)).toBe(true)
      return out
    }
    const stored = parseInt(cstr(h, 148, 8).trim(), 8)
    let sum = 0
    for (let i = 0; i < 512; i++) sum += i >= 148 && i < 156 ? 0x20 : h[i]
    expect(stored).toBe(sum)
    expect(cstr(h, 257, 6)).toBe("ustar")
    const name = cstr(h, 0, 100)
    const prefix = cstr(h, 345, 155)
    const size = parseInt(cstr(h, 124, 12), 8)
    out.push({
      path: prefix ? `${prefix}/${name}` : name,
      mode: cstr(h, 100, 8),
      size,
      mtime: parseInt(cstr(h, 136, 12), 8),
      typeflag: String.fromCharCode(h[156]),
      data: buf.slice(off + 512, off + 512 + size),
    })
    off += 512 + Math.ceil(size / 512) * 512
  }
  throw new Error("missing end-of-archive blocks")
}

async function pack(entries: TarEntry[], mtime = 1700000000) {
  const blob = await createTar(entries, { mtime })
  return { blob, bytes: new Uint8Array(await blob.arrayBuffer()) }
}

describe("buildTarHeader", () => {
  it("writes the exact ustar header bytes for a small file", () => {
    const h = buildTarHeader("hello.txt", 5, 0o14000000000)
    expect(h.length).toBe(512)
    expect(cstr(h, 0, 100)).toBe("hello.txt")
    expect(dec.decode(h.subarray(100, 108))).toBe("0000644\0")
    expect(dec.decode(h.subarray(108, 116))).toBe("0000000\0")
    expect(dec.decode(h.subarray(116, 124))).toBe("0000000\0")
    expect(dec.decode(h.subarray(124, 136))).toBe("00000000005\0")
    expect(dec.decode(h.subarray(136, 148))).toBe("14000000000\0")
    expect(h[156]).toBe(0x30)
    expect(dec.decode(h.subarray(257, 263))).toBe("ustar\0")
    expect(dec.decode(h.subarray(263, 265))).toBe("00")
    expect(h.subarray(345, 500).every((b) => b === 0)).toBe(true)

    // Checksum: sum of all bytes with the checksum field counted as 8 spaces;
    // stored as 6 octal digits, NUL, space.
    let sum = 0
    for (let i = 0; i < 512; i++) sum += i >= 148 && i < 156 ? 0x20 : h[i]
    expect(dec.decode(h.subarray(148, 154))).toBe(sum.toString(8).padStart(6, "0"))
    expect(h[154]).toBe(0)
    expect(h[155]).toBe(0x20)
  })

  it("has a checksum matching an independent sum for name 'a', size 0, mtime 0", () => {
    const h = buildTarHeader("a", 0, 0)
    let expected = 8 * 0x20 // checksum field as spaces
    expected += "a".charCodeAt(0)
    expected += [..."0000644"].reduce((s, c) => s + c.charCodeAt(0), 0) // mode
    expected += [..."0000000"].reduce((s, c) => s + c.charCodeAt(0), 0) * 2 // uid, gid
    expected += [..."00000000000"].reduce((s, c) => s + c.charCodeAt(0), 0) * 2 // size, mtime
    expected += 0x30 // typeflag
    expected += [..."ustar"].reduce((s, c) => s + c.charCodeAt(0), 0) + 2 * 0x30 // magic + version
    expect(dec.decode(h.subarray(148, 154))).toBe(expected.toString(8).padStart(6, "0"))
  })

  it.each([-1, 1.5, 0o77777777777 + 1])("rejects unsupported size %s", (size) => {
    expect(() => buildTarHeader("a", size, 0)).toThrow(/size/)
  })
})

describe("splitTarPath", () => {
  const long = (n: number, ch = "x") => ch.repeat(n)

  it("keeps short paths in name", () => {
    expect(splitTarPath("src/main.py")).toEqual({ prefix: "", name: "src/main.py" })
    const p = long(100)
    expect(splitTarPath(p)).toEqual({ prefix: "", name: p })
  })

  it("uses the prefix field for paths over 100 bytes", () => {
    const dir = `${long(60, "a")}/${long(60, "b")}`
    const path = `${dir}/file.txt`
    const { prefix, name } = splitTarPath(path)
    expect(`${prefix}/${name}`).toBe(path)
    expect(name.length).toBeLessThanOrEqual(100)
    expect(prefix.length).toBeLessThanOrEqual(155)
    expect(prefix).not.toBe("")
  })

  it("accepts a 255-byte path", () => {
    const path = `${long(154, "d")}/${long(100, "f")}`
    expect(path.length).toBe(255)
    expect(splitTarPath(path)).toEqual({ prefix: long(154, "d"), name: long(100, "f") })
  })

  it.each([
    ["over 255 bytes", `${long(155, "d")}/${long(100, "f")}`, /too long/],
    ["no slash to split at", long(101), /cannot be split/],
    ["segment too long for name", `a/${long(101)}`, /cannot be split/],
    ["empty", "", /empty/],
    ["absolute", "/etc/passwd", /invalid/],
    ["parent segment", "a/../b", /invalid/],
    ["trailing slash", "a/", /invalid/],
    ["double slash", "a//b", /invalid/],
  ])("rejects %s", (_n, path, err) => {
    expect(() => splitTarPath(path)).toThrow(err)
  })

  it("measures length in UTF-8 bytes", () => {
    // 60 x 2-byte chars = 120 bytes: must be split, and the name must fit in 100 bytes.
    const path = `${"é".repeat(30)}/${"é".repeat(30)}`
    const { prefix, name } = splitTarPath(path)
    expect(`${prefix}/${name}`).toBe(path)
    expect(enc.encode(name).length).toBeLessThanOrEqual(100)
  })
})

describe("createTar", () => {
  it("produces a parseable archive of regular files", async () => {
    const big = new Uint8Array(1500).map((_, i) => i % 251)
    const { blob, bytes } = await pack([
      entry("Dockerfile", "FROM scratch\n"),
      entry("src/main.py", "print(1)\n"),
      entry("empty.txt", ""),
      entry("data/blob.bin", big),
    ])
    expect(blob.type).toBe("application/x-tar")
    expect(bytes.length % 512).toBe(0)

    const files = parseTar(bytes)
    expect(files.map((f) => f.path)).toEqual(["Dockerfile", "src/main.py", "empty.txt", "data/blob.bin"])
    expect(files.every((f) => f.typeflag === "0" && f.mode === "0000644" && f.mtime === 1700000000)).toBe(true)
    expect(dec.decode(files[0].data)).toBe("FROM scratch\n")
    expect(dec.decode(files[1].data)).toBe("print(1)\n")
    expect(files[2].size).toBe(0)
    expect(Array.from(files[3].data)).toEqual(Array.from(big))
  })

  it("pads content to 512 bytes and ends with two zero blocks", async () => {
    const { bytes } = await pack([entry("a", "x".repeat(512)), entry("b", "y")])
    // a: header + 512, b: header + 512 (padded), end: 1024
    expect(bytes.length).toBe(512 + 512 + 512 + 512 + 1024)
    expect(bytes.subarray(bytes.length - 1024).every((b) => b === 0)).toBe(true)
    expect(parseTar(bytes).map((f) => f.size)).toEqual([512, 1])
  })

  it("is just two zero blocks for no entries", async () => {
    const { bytes } = await pack([])
    expect(bytes.length).toBe(1024)
    expect(bytes.every((b) => b === 0)).toBe(true)
  })

  it("round-trips long paths via the prefix field", async () => {
    const path = `${"a".repeat(80)}/${"b".repeat(80)}/main.py`
    const { bytes } = await pack([entry(path, "ok")])
    const [file] = parseTar(bytes)
    expect(file.path).toBe(path)
    expect(dec.decode(file.data)).toBe("ok")
  })

  it("accepts an async iterable of entries", async () => {
    async function* gen() {
      yield entry("one", "1")
      yield entry("two", "22")
    }
    const { bytes } = await pack(gen() as unknown as TarEntry[])
    expect(parseTar(bytes).map((f) => f.path)).toEqual(["one", "two"])
  })

  it("reads entries lazily, one after another", async () => {
    const order: string[] = []
    const lazy = (path: string): TarEntry => ({
      path,
      size: 1,
      read: async () => {
        order.push(path)
        return new Uint8Array([65]).buffer
      },
    })
    const entries = [lazy("a"), lazy("b")]
    expect(order).toEqual([])
    await createTar(entries)
    expect(order).toEqual(["a", "b"])
  })

  it("throws for paths over 255 bytes", async () => {
    await expect(createTar([entry(`${"a".repeat(200)}/${"b".repeat(100)}`, "x")])).rejects.toThrow(/too long/)
  })

  it("throws when the content length differs from the declared size", async () => {
    const liar: TarEntry = { path: "a", size: 10, read: async () => new Uint8Array(3).buffer }
    await expect(createTar([liar])).rejects.toThrow(/changed while packing/)
  })

  it("propagates read failures", async () => {
    const bad: TarEntry = { path: "a", size: 1, read: async () => Promise.reject(new Error("denied")) }
    await expect(createTar([bad])).rejects.toThrow("denied")
  })
})
