import "@testing-library/jest-dom/vitest"

// Some Node versions expose a localStorage stub that shadows happy-dom's and
// is unusable without a backing file. Provide an in-memory Storage so code
// that persists UI state can be tested.
if (typeof window !== "undefined" && typeof window.localStorage?.getItem !== "function") {
  const data = new Map<string, string>()
  const memoryStorage: Storage = {
    get length() {
      return data.size
    },
    clear: () => data.clear(),
    getItem: (key) => data.get(key) ?? null,
    key: (index) => Array.from(data.keys())[index] ?? null,
    removeItem: (key) => {
      data.delete(key)
    },
    setItem: (key, value) => {
      data.set(key, String(value))
    },
  }
  Object.defineProperty(window, "localStorage", { value: memoryStorage, configurable: true })
  Object.defineProperty(globalThis, "localStorage", { value: memoryStorage, configurable: true })
}
