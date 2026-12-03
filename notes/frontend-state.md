# What the screen remembers

Each screen has a little scratchpad called **state**. The catalog remembers which robot you picked. The chat window remembers what you typed. Close chat and its scratchpad clears.

The **Deployed** page asks the front desk every 30 seconds which robots are running.

## Frontend: how React state works here

The UI is a small client-side React app. There is no global store. Each page or dialog owns its own state with `useState`, and data comes from a generated API client.

## Stack and delivery

- **Next.js App Router, React 18**, Tailwind, shadcn/Radix primitives (`ui/components/ui/`), `next-themes`, `sonner` toasts.
- Pages are `"use client"` components that fetch in the browser.
- Production is a **static export** (`NEXT_BUILD_EXPORT=true`). The Go server embeds it (`//go:embed all:ui/dist`) and serves it with an `index.html` fallback. In dev, `next.config.js` rewrites `/v0` and `/api` to `localhost:12121`.

## What is not used

No Redux, Zustand, Jotai, React Query or SWR. The only context is `ThemeProvider` (`next-themes`) and Radix's internal tab context. There is no URL-synced state (no `useSearchParams`), no `localStorage`, and no server components doing data work.

## Data layer

```mermaid
flowchart LR
    OA["openapi.yaml"] -->|"npm run generate (hey-api)"| GEN["lib/api/sdk.gen.ts<br/>types.gen.ts"]
    GEN --> ADM["lib/admin-api.ts<br/>sets baseUrl, re-exports"]
    SHIM["lib/ui-shims.ts<br/>v1alpha1 envelope to legacy shapes"] --> ADM
    FLAT["lib/deployment-flat.ts<br/>Deployment to FlatDeployment"] --> PAGES
    ADM --> PAGES["Pages and dialogs"]
```

The generated SDK returns typed `{data}` and throws on errors when `throwOnError: true`. `ui-shims.ts` keeps older components working against the new resource envelope (`listServersV0`, `deployServer`). `deployment-flat.ts` reduces a Deployment's conditions to a simple status (`deployed`, `deploying`, `failed`, ...).

## State ownership

```mermaid
flowchart TD
    L["layout.tsx<br/>ThemeProvider, Navigation, Footer, Toaster"] --> CAT
    L --> DEP
    subgraph CAT["Catalog page (app/page.tsx)"]
        C1["raw and grouped lists per kind"]
        C2["search, sort, filters"]
        C3["filtered lists (derived)"]
        C4["selected item (opens Sheet)"]
        C5["dialog open flags, deploy targets"]
    end
    subgraph DEP["Deployed page (app/deployed/page.tsx)"]
        D1["deployments list"]
        D2["filters"]
        D3["serverToRemove (confirm dialog)"]
        D4["chatTarget (chat dialog)"]
    end
    CAT --> DD["DeployDialog<br/>own form state"]
    DEP --> CD["AgentChatDialog<br/>own transcript state"]
```

## Patterns

**1. The page owns the data (catalog).** `fetchData()` pages through each kind with cursor loops, groups rows by name (latest tag wins, `tagCount` and `allTags` attached) and stores the result in state. Filter effects write `filtered*` lists into state when the search, sort or filter inputs change. Clicking a card sets `selectedX`, and a non-null value opens the detail `Sheet`.

**2. Non-null target means "dialog open".** `deployAgentTarget`, `serverToRemove` and `chatTarget` hold the item being acted on. Setting one opens the dialog and clearing it closes it. This avoids a separate boolean.

**3. Refetch instead of cache.** After an action the page calls `fetchData()` again (`onDeploySuccess={fetchData}`, `onServerAdded={fetchData}`). There is no cache to invalidate. The Deployed page also polls: a `useEffect` starts `setInterval(fetchDeployments, 30000)` and clears it on cleanup. Removal updates the list optimistically, then refetches.

**4. Dialogs own their form state.** `DeployDialog` keeps `config`, `newKey`, `newValue`, `runtimeId`, `deploying`, `error` and `success`. It resets them on close. On success it shows a message, then a 1.5 s `setTimeout` closes it and calls `onDeploySuccess`.

**5. Chat dialog.** `AgentChatDialog` is rendered with `key={deployment.id}`, so a different deployment gets a fresh instance and state.

| State | Kind | Why |
|---|---|---|
| `messages` | `useState` | Drives the transcript. |
| `input` | `useState` | Controlled textarea. |
| `sending` | `useState` | Disables input and shows "Thinking...". |
| `error` | `useState` | Shows the alert. |
| `contextId` | `useRef` | Must persist across turns but never needs a re-render. |
| `endRef`, `inputRef` | `useRef` | Scroll to the latest message and refocus after a reply. |

Send flow: append the user message, set `sending`, call the SDK, then append the reply and store `contextId`. On error, remove the message, restore the draft and show the error.

## Gotchas

- **Derived state kept in state.** The catalog's `filtered*` lists are written from effects. `useMemo` would avoid the extra render and stale-state risk.
- **Error shape.** The generated client throws the parsed error body (a problem JSON object), not an `Error`. Code that checks `err instanceof Error` falls back to a generic message. `AgentChatDialog` has `errorMessage()` to read `detail` and `title`.
- **No cancellation.** In-flight requests aren't aborted when a component unmounts. React 18 tolerates the late `setState`.
- **Catalog doesn't poll.** It fetches on load and after actions, so new deployments show up on the Deployed page, not the catalog.
- **Runtime is typed by hand.** `DeployDialog` takes the Runtime name as free text.
