"use client"

import { useEffect, useState } from "react"
import { AgentResponse } from "@/lib/admin-api"
import { getAgentCompliance } from "@/lib/compliance-api"
import type { AgentComplianceView } from "@/lib/ui-shims"
import { ComplianceReport } from "@/components/compliance-report"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import {
  Calendar,
  Bot,
  Clock,
  Github,
  ExternalLink,
  History,
} from "lucide-react"

interface AgentDetailProps {
  agent: AgentResponse
  allTags?: AgentResponse[]
}

export function AgentDetail({ agent, allTags: allTagsProp }: AgentDetailProps) {
  const [selectedTag, setSelectedTag] = useState<AgentResponse>(agent)

  const allTags = allTagsProp || [agent]

  const { agent: agentData, _meta } = selectedTag
  const official = _meta?.['io.modelcontextprotocol.registry/official']
  const storedCompliance = agentData.compliance
  const liveKey = `${agentData.namespace ?? "default"}/${agentData.name}:${agentData.tag}`
  const [live, setLive] = useState<{ key: string; report: AgentComplianceView } | null>(null)
  useEffect(() => {
    if (storedCompliance) return
    const controller = new AbortController()
    getAgentCompliance(agentData.name, agentData.tag, agentData.namespace, controller.signal)
      .then((report) => setLive({ key: liveKey, report }))
      .catch(() => {})
    return () => controller.abort()
  }, [storedCompliance, liveKey, agentData.name, agentData.tag, agentData.namespace])
  const compliance = storedCompliance ?? (live?.key === liveKey ? live.report : undefined)
  const previewNote =
    !storedCompliance && compliance?.enforced === false
      ? "Enforcement is off on this server, so this is a preview. The registry accepts the agent either way."
      : undefined

  const handleTagChange = (tag: string) => {
    const newTag = allTags.find(v => v.agent.tag === tag)
    if (newTag) setSelectedTag(newTag)
  }

  const formatDate = (dateString: string) => {
    try {
      return new Date(dateString).toLocaleString('en-US', {
        year: 'numeric',
        month: 'long',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
    } catch {
      return dateString
    }
  }

  return (
    <div className="space-y-6">
        {/* Header */}
        <div className="flex items-start gap-4">
          <div className="w-12 h-12 rounded bg-primary/8 flex items-center justify-center flex-shrink-0">
            <Bot className="h-6 w-6 text-primary" />
          </div>
          <div className="flex-1 min-w-0">
            <div className="flex items-center gap-2 mb-1">
              <h1 className="text-2xl font-bold truncate">{agentData.name}</h1>
            </div>
          </div>
        </div>

        {/* Tag selector */}
        {allTags.length > 1 && (
          <div className="flex items-center gap-3 px-3 py-2 bg-accent/50 border border-primary/10 rounded-md">
            <History className="h-4 w-4 text-muted-foreground" />
            <span className="text-sm">{allTags.length} tags</span>
            <Select value={selectedTag.agent.tag} onValueChange={handleTagChange}>
              <SelectTrigger className="w-[160px] h-7 text-sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {allTags.map((tag) => (
                  <SelectItem key={tag.agent.tag} value={tag.agent.tag}>
                    {tag.agent.tag}
                    {tag.agent.tag === agent.agent.tag && " (latest)"}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}

        {/* Quick info */}
        <div className="flex flex-wrap gap-2">
          {official?.publishedAt && (
            <span className="flex items-center gap-1.5 px-2.5 py-1 bg-muted rounded text-sm">
              <Calendar className="h-3 w-3 text-muted-foreground" />
              {formatDate(official.publishedAt)}
            </span>
          )}
          {official?.updatedAt && (
            <span className="flex items-center gap-1.5 px-2.5 py-1 bg-muted rounded text-sm">
              <Clock className="h-3 w-3 text-muted-foreground" />
              {formatDate(official.updatedAt)}
            </span>
          )}
        </div>

        <div className="space-y-6">
            {agentData.description && (
              <section>
                <h3 className="text-sm font-semibold uppercase tracking-wider text-muted-foreground mb-2">Description</h3>
                <p className="text-[15px] leading-relaxed">{agentData.description}</p>
              </section>
            )}

            {compliance && (
              <section>
                <h3 className="text-sm font-semibold uppercase tracking-wider text-muted-foreground mb-2">Standard</h3>
                <ComplianceReport compliance={compliance} standard={agentData.standard} note={previewNote} />
              </section>
            )}

        </div>
    </div>
  )
}
