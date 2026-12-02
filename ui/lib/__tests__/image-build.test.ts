import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  ImageBuildError,
  describeImageBuildError,
  getImageBuild,
  getImageBuildConfig,
  startImageBuild,
} from "@/lib/image-build"

const fetchMock = vi.fn()

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })
}

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal("fetch", fetchMock)
  vi.stubEnv("NEXT_PUBLIC_API_URL", "http://registry.test:8080/")
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

describe("getImageBuildConfig", () => {
  it("GETs the config from the configured base URL", async () => {
    fetchMock.mockResolvedValue(json(200, { enabled: true }))
    await expect(getImageBuildConfig()).resolves.toEqual({ enabled: true })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe("http://registry.test:8080/v0/image-builds/config")
    expect(init.method).toBe("GET")
  })

  it("falls back to the page origin when no API URL is configured", async () => {
    vi.stubEnv("NEXT_PUBLIC_API_URL", "")
    fetchMock.mockResolvedValue(json(200, { enabled: false }))
    await getImageBuildConfig()
    expect(fetchMock.mock.calls[0][0]).toBe(`${window.location.origin}/v0/image-builds/config`)
  })

  it("normalises a missing flag to disabled", async () => {
    fetchMock.mockResolvedValue(json(200, {}))
    await expect(getImageBuildConfig()).resolves.toEqual({ enabled: false })
  })

  it("throws ImageBuildError on failure", async () => {
    fetchMock.mockResolvedValue(json(500, { title: "Internal Server Error", status: 500 }))
    await expect(getImageBuildConfig()).rejects.toMatchObject({ name: "ImageBuildError", status: 500 })
  })
})

describe("startImageBuild", () => {
  it("POSTs the tar with the url-encoded image reference", async () => {
    const started = { id: "b1", image: "localhost:5001/a b:latest", status: "running", phase: "building" }
    fetchMock.mockResolvedValue(json(202, started))
    const tar = new Blob(["tar-bytes"], { type: "application/x-tar" })
    const signal = new AbortController().signal

    await expect(startImageBuild("localhost:5001/a b:latest", tar, { signal })).resolves.toEqual(started)

    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe("http://registry.test:8080/v0/image-builds?image=localhost%3A5001%2Fa%20b%3Alatest")
    expect(init.method).toBe("POST")
    expect(init.headers["Content-Type"]).toBe("application/x-tar")
    expect(init.body).toBe(tar)
    expect(init.signal).toBe(signal)
  })

  it.each([
    [501, "Not Implemented", "image builds are disabled"],
    [400, "Bad Request", "no top-level Dockerfile"],
    [403, "Forbidden", "admin required"],
    [413, "Request Entity Too Large", "build context too large"],
  ])("surfaces problem+json for %s", async (status, title, detail) => {
    fetchMock.mockResolvedValue(json(status, { title, status, detail }))
    const err = await startImageBuild("a:b", new Blob([])).catch((e) => e)
    expect(err).toBeInstanceOf(ImageBuildError)
    expect(err).toMatchObject({ status, title, detail, message: detail })
    expect(describeImageBuildError(err, "fallback")).toBe(detail)
  })

  it("describes a 409 as a build already running", async () => {
    fetchMock.mockResolvedValue(json(409, { title: "Conflict", status: 409, detail: "build b0 is running" }))
    const err = await startImageBuild("a:b", new Blob([])).catch((e) => e)
    expect(err.status).toBe(409)
    expect(describeImageBuildError(err, "fallback")).toMatch(/another image build is already running/i)
  })

  it("copes with a non-JSON error body", async () => {
    fetchMock.mockResolvedValue(new Response("bad gateway", { status: 502, statusText: "Bad Gateway" }))
    const err = await startImageBuild("a:b", new Blob([])).catch((e) => e)
    expect(err).toMatchObject({ status: 502, title: "Bad Gateway" })
    expect(describeImageBuildError(err, "fallback")).toBe("Bad Gateway")
  })
})

describe("getImageBuild", () => {
  it("polls with the since offset", async () => {
    const state = { id: "b/1", image: "a:b", status: "running", phase: "pushing", log: "hi", nextOffset: 12 }
    fetchMock.mockResolvedValue(json(200, state))
    await expect(getImageBuild("b/1", 5)).resolves.toEqual(state)
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe("http://registry.test:8080/v0/image-builds/b%2F1?since=5")
    expect(init.method).toBe("GET")
  })

  it("reports an unknown id as a 404 ImageBuildError", async () => {
    fetchMock.mockResolvedValue(json(404, { title: "Not Found", status: 404, detail: "unknown build" }))
    await expect(getImageBuild("nope", 0)).rejects.toMatchObject({ status: 404, message: "unknown build" })
  })
})

describe("describeImageBuildError", () => {
  it.each([
    ["string", "boom", "boom"],
    ["Error", new Error("bad"), "bad"],
    ["problem detail", { title: "Conflict", detail: "already exists" }, "already exists"],
    ["problem title", { title: "Conflict" }, "Conflict"],
    ["ImageBuildError title only", new ImageBuildError(500, "Oops"), "Oops"],
    ["unknown", {}, "fallback"],
    ["null", null, "fallback"],
  ])("%s", (_n, err, want) => {
    expect(describeImageBuildError(err, "fallback")).toBe(want)
  })
})
