"use client"

import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AgentCard } from "@/components/agent-card"
import { AgentDetail } from "@/components/agent-detail"
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet"
import { AgentFolderDrop } from "@/components/agent-folder-drop"
import { DeployDialog } from "@/components/deploy-dialog"
import { DeleteAgentDialog } from "@/components/delete-agent-dialog"
import { RejectedUploadCard, RejectedUploadDetail } from "@/components/rejected-upload"
import { listAgentsV0, AgentResponse } from "@/lib/admin-api"
import { checkAgentManifest } from "@/lib/compliance-api"
import {
  loadRejectedUploads,
  refreshRejectedUploads,
  removeRejectedUpload,
  type RejectedUpload,
} from "@/lib/rejected-uploads"
import {
  Search,
  RefreshCw,
  Bot,
  X,
} from "lucide-react"

type CatalogTab = "agents" | "rejected"

// Grouped agent type
interface GroupedAgent extends AgentResponse {
  tagCount: number
  allTags: AgentResponse[]
}

export default function AdminPage() {
  const [groupedAgents, setGroupedAgents] = useState<GroupedAgent[]>([])
  const [filteredAgents, setFilteredAgents] = useState<GroupedAgent[]>([])
  const [searchQuery, setSearchQuery] = useState("")
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [selectedAgent, setSelectedAgent] = useState<GroupedAgent | null>(null)
  const [deployAgentTarget, setDeployAgentTarget] = useState<AgentResponse | null>(null)
  const [agentToDelete, setAgentToDelete] = useState<GroupedAgent | null>(null)
  const [tab, setTab] = useState<CatalogTab>("agents")
  const [rejectedUploads, setRejectedUploads] = useState<RejectedUpload[]>([])
  const [selectedRejected, setSelectedRejected] = useState<RejectedUpload | null>(null)

  const groupAgentsByName = (agents: AgentResponse[]): GroupedAgent[] => {
    const grouped = new Map<string, AgentResponse[]>()

    agents.forEach((agent) => {
      const name = agent.agent.name
      if (!grouped.has(name)) {
        grouped.set(name, [])
      }
      grouped.get(name)!.push(agent)
    })

    return Array.from(grouped.entries()).map(([, tags]) => {
      const sortedTags = [...tags].sort((a, b) => {
        const dateA = a._meta?.['io.modelcontextprotocol.registry/official']?.publishedAt
        const dateB = b._meta?.['io.modelcontextprotocol.registry/official']?.publishedAt
        if (dateA && dateB) {
          return new Date(dateB).getTime() - new Date(dateA).getTime()
        }
        return (b.agent.tag || '').localeCompare(a.agent.tag || '')
      })

      const latestTag = sortedTags[0]
      return {
        ...latestTag,
        tagCount: tags.length,
        allTags: sortedTags,
      }
    })
  }

  const fetchData = async (silent = false) => {
    try {
      if (!silent) setLoading(true)
      setError(null)

      const allAgents: AgentResponse[] = []
      let agentCursor: string | undefined
      do {
        const { data: agentData } = await listAgentsV0({
          query: { cursor: agentCursor, limit: 100 },
          throwOnError: true,
        })
        allAgents.push(...agentData.agents)
        agentCursor = agentData.metadata.nextCursor
      } while (agentCursor)
      const groupedA = groupAgentsByName(allAgents)
      setGroupedAgents(groupedA)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to fetch data")
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => { fetchData() }, [])
  useEffect(() => {
    // Show the saved list at once, then check each saved manifest again so the Rejected tab
    // always reflects the current checks and not the ones in force when it was recorded.
    setRejectedUploads(loadRejectedUploads())
    let cancelled = false
    refreshRejectedUploads(checkAgentManifest).then((next) => {
      if (cancelled) return
      setRejectedUploads(next)
      setSelectedRejected((current) => (current ? next.find((e) => e.id === current.id) ?? current : current))
    })
    return () => { cancelled = true }
  }, [])

  /** Refreshes now and again after a delay, since the compliance result is stored shortly after upload. */
  const handleRegistered = () => {
    setRejectedUploads(loadRejectedUploads())
    fetchData()
    setTimeout(() => fetchData(true), 3000)
  }

  const handleRejected = () => {
    setRejectedUploads(loadRejectedUploads())
    setTab("rejected")
  }

  const dismissRejected = (id: string) => {
    setRejectedUploads(removeRejectedUpload(id))
    setSelectedRejected((current) => (current?.id === id ? null : current))
  }

  const isSheetOpen = !!selectedAgent
  const closeSheet = () => {
    setSelectedAgent(null)
  }

  // Filter and sort agents
  useEffect(() => {
    let filtered = [...groupedAgents]

    if (searchQuery) {
      const query = searchQuery.toLowerCase()
      filtered = filtered.filter(({ agent }) =>
        agent.name?.toLowerCase().includes(query) ||
        agent.description?.toLowerCase().includes(query)
      )
    }

    filtered.sort((a, b) => a.agent.name.localeCompare(b.agent.name))

    setFilteredAgents(filtered)
  }, [searchQuery, groupedAgents])

  const filteredRejected = searchQuery
    ? rejectedUploads.filter((upload) =>
        upload.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        upload.description?.toLowerCase().includes(searchQuery.toLowerCase()),
      )
    : rejectedUploads

  if (loading) {
    return (
      <div className="min-h-[60vh] flex items-center justify-center">
        <div className="text-center space-y-3">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-primary border-t-transparent mx-auto" />
          <p className="text-sm text-muted-foreground">Loading registry...</p>
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="min-h-[60vh] flex items-center justify-center">
        <div className="text-center space-y-3">
          <p className="text-lg font-semibold">Failed to load registry</p>
          <p className="text-sm text-muted-foreground max-w-md">{error}</p>
          <Button onClick={() => fetchData()} size="sm">Retry</Button>
        </div>
      </div>
    )
  }

  return (
    <main className="bg-background">
      <div className="container mx-auto px-6">
        {/* Header with count */}
        <div className="flex items-center justify-between border-b pt-4">
          <div className="flex items-center gap-1" role="tablist" aria-label="Catalog">
            <CatalogTabButton
              active={tab === "agents"}
              onClick={() => setTab("agents")}
              icon={<Bot className="h-3.5 w-3.5" />}
              label="Agents"
              count={groupedAgents.length}
            />
            <CatalogTabButton
              active={tab === "rejected"}
              onClick={() => setTab("rejected")}
              icon={<X className="h-3.5 w-3.5" />}
              label="Rejected"
              count={rejectedUploads.length}
              alert={rejectedUploads.length > 0}
            />
          </div>

          <div className="flex items-center gap-2 pb-2">
            <AgentFolderDrop onRegistered={handleRegistered} onRejected={handleRejected} className="h-8" />

            <Button variant="ghost" size="icon" className="h-8 w-8" onClick={() => fetchData()} title="Refresh">
              <RefreshCw className="h-3.5 w-3.5" />
            </Button>
          </div>
        </div>

        {/* Search */}
        <div className="flex items-center gap-3 py-4">
          <div className="relative flex-1 max-w-sm">
            <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground" />
            <Input
              placeholder="Search agents..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="pl-9 h-10 text-[15px]"
            />
          </div>
        </div>

        {/* Results */}
        <div className="pb-12">
          {tab === "rejected" ? (
            filteredRejected.length === 0 ? (
              <EmptyState
                icon={<X className="h-8 w-8 text-muted-foreground" />}
                title={rejectedUploads.length === 0 ? "No rejected uploads" : "No rejected uploads match your search"}
                description={
                  rejectedUploads.length === 0
                    ? "Agents the registry refuses because they do not meet the standard show up here"
                    : "Try adjusting your search"
                }
              />
            ) : (
              <div className="divide-y">
                {filteredRejected.map((upload) => (
                  <RejectedUploadCard
                    key={upload.id}
                    upload={upload}
                    onClick={() => setSelectedRejected(upload)}
                    onDismiss={() => dismissRejected(upload.id)}
                  />
                ))}
              </div>
            )
          ) : filteredAgents.length === 0 ? (
            <EmptyState
              icon={<Bot className="h-8 w-8 text-muted-foreground" />}
              title={groupedAgents.length === 0 ? "No agents in registry" : "No agents match your filters"}
              description={groupedAgents.length === 0 ? "Use Add agent to drop in an agent folder and get started" : "Try adjusting your search"}
            />
          ) : (
            <div className="divide-y">
              {filteredAgents.map((agent, index) => (
                <AgentCard
                  key={`${agent.agent.name}-${agent.agent.tag}-${index}`}
                  agent={agent}
                  tagCount={agent.tagCount}
                  onClick={() => setSelectedAgent(agent)}
                  showDeploy
                  showDelete
                  onDelete={() => setAgentToDelete(agent)}
                  onDeploy={(a) => setDeployAgentTarget(a)}
                />
              ))}
            </div>
          )}
        </div>
      </div>

      <DeleteAgentDialog
        agent={agentToDelete}
        onOpenChange={(open) => { if (!open) setAgentToDelete(null) }}
        onDeleted={() => { setSelectedAgent(null); fetchData() }}
      />

      <DeployDialog
        open={!!deployAgentTarget}
        onOpenChange={(open) => { if (!open) setDeployAgentTarget(null) }}
        agent={deployAgentTarget}
        onDeploySuccess={() => fetchData()}
      />

      <Sheet open={isSheetOpen} onOpenChange={(open) => !open && closeSheet()}>
        <SheetContent side="right" className="w-full sm:max-w-2xl overflow-y-auto">
          <SheetTitle className="sr-only">
            {selectedAgent ? selectedAgent.agent.name : 'Details'}
          </SheetTitle>
          {selectedAgent && <AgentDetail agent={selectedAgent} allTags={selectedAgent.allTags} />}
        </SheetContent>
      </Sheet>

      <Sheet open={!!selectedRejected} onOpenChange={(open) => !open && setSelectedRejected(null)}>
        <SheetContent side="right" className="w-full sm:max-w-2xl overflow-y-auto">
          <SheetTitle className="sr-only">
            {selectedRejected ? `${selectedRejected.name} (rejected)` : 'Details'}
          </SheetTitle>
          {selectedRejected && <RejectedUploadDetail upload={selectedRejected} />}
        </SheetContent>
      </Sheet>
    </main>
  )
}

function CatalogTabButton({ active, onClick, icon, label, count, alert = false }: {
  active: boolean
  onClick: () => void
  icon: React.ReactNode
  label: string
  count: number
  alert?: boolean
}) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={
        "relative flex items-center gap-2 px-4 py-3 text-[15px] font-medium transition-colors " +
        (active ? "text-foreground" : "text-muted-foreground hover:text-foreground")
      }
    >
      <span className={"h-4 w-4 flex items-center justify-center " + (alert ? "text-red-600 dark:text-red-400" : "text-primary")}>
        {icon}
      </span>
      {label}
      <span
        className={
          "text-[13px] tabular-nums px-1.5 py-0.5 rounded-full " +
          (alert ? "bg-red-500/15 text-red-600 dark:text-red-400" : "bg-primary/10 text-primary")
        }
      >
        {count}
      </span>
      {active && <span className="absolute bottom-0 left-2 right-2 h-0.5 bg-primary rounded-full" />}
    </button>
  )
}

function EmptyState({ icon, title, description, action }: {
  icon: React.ReactNode
  title: string
  description: string
  action?: React.ReactNode
}) {
  return (
    <div className="flex flex-col items-center justify-center py-20 text-center">
      <div className="mb-4 opacity-40">{icon}</div>
      <p className="text-base font-medium mb-1">{title}</p>
      <p className="text-sm text-muted-foreground mb-4 max-w-xs">{description}</p>
      {action}
    </div>
  )
}
