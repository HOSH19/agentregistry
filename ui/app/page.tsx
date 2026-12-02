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
import { listAgentsV0, AgentResponse } from "@/lib/admin-api"
import {
  Search,
  RefreshCw,
  Bot,
} from "lucide-react"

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

  const fetchData = async () => {
    try {
      setLoading(true)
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
          <Button onClick={fetchData} size="sm">Retry</Button>
        </div>
      </div>
    )
  }

  return (
    <main className="bg-background">
      <div className="container mx-auto px-6">
        {/* Header with count */}
        <div className="flex items-center justify-between border-b pt-4">
          <div className="flex items-center gap-1">
            <div className="relative flex items-center gap-2 px-4 py-3 text-[15px] font-medium text-foreground">
              <span className="h-4 w-4 flex items-center justify-center text-primary">
                <Bot className="h-3.5 w-3.5" />
              </span>
              Agents
              <span className="text-[13px] tabular-nums px-1.5 py-0.5 rounded-full bg-primary/10 text-primary">
                {groupedAgents.length}
              </span>
              <span className="absolute bottom-0 left-2 right-2 h-0.5 bg-primary rounded-full" />
            </div>
          </div>

          <div className="flex items-center gap-2 pb-2">
            <AgentFolderDrop onRegistered={fetchData} className="h-8" />

            <Button variant="ghost" size="icon" className="h-8 w-8" onClick={fetchData} title="Refresh">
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
          {filteredAgents.length === 0 ? (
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
        onDeploySuccess={fetchData}
      />

      <Sheet open={isSheetOpen} onOpenChange={(open) => !open && closeSheet()}>
        <SheetContent side="right" className="w-full sm:max-w-2xl overflow-y-auto">
          <SheetTitle className="sr-only">
            {selectedAgent ? selectedAgent.agent.name : 'Details'}
          </SheetTitle>
          {selectedAgent && <AgentDetail agent={selectedAgent} allTags={selectedAgent.allTags} />}
        </SheetContent>
      </Sheet>
    </main>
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
