"use client"

// DeleteAgentDialog confirms and performs removal of an agent template from
// the catalog. A catalog entry can have several tags (versions); removing the
// agent deletes every one of them. Running deployments are NOT touched: they
// are managed on the Deployed page.
//
//   <DeleteAgentDialog
//     agent={agentToDelete}               // null closes the dialog
//     onOpenChange={(open) => !open && setAgentToDelete(null)}
//     onDeleted={fetchData}
//   />

import { useState } from "react"
import { Loader2, Trash2 } from "lucide-react"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { deleteAgent, type AgentResponse } from "@/lib/admin-api"
import { describeError } from "@/lib/agent-folder"

export interface DeletableAgent extends AgentResponse {
  // Every tag (version) of the agent. When omitted only `agent` itself is deleted.
  allTags?: AgentResponse[]
}

interface DeleteAgentDialogProps {
  agent: DeletableAgent | null
  onOpenChange: (open: boolean) => void
  onDeleted: () => void
}

export function DeleteAgentDialog({ agent, onOpenChange, onDeleted }: DeleteAgentDialogProps) {
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const tags = agent ? (agent.allTags?.length ? agent.allTags : [agent]) : []

  const close = () => {
    if (deleting) return
    setError(null)
    onOpenChange(false)
  }

  const confirm = async () => {
    if (!agent) return
    setDeleting(true)
    setError(null)
    const failed: string[] = []
    let firstError: unknown
    for (const t of tags) {
      const { name, tag, namespace } = t.agent
      try {
        await deleteAgent({
          path: { name, tag },
          query: namespace && namespace !== "default" ? { namespace } : undefined,
          throwOnError: true,
        })
      } catch (err) {
        failed.push(tag)
        firstError ??= err
      }
    }
    setDeleting(false)

    // Refresh whatever did get deleted, even on a partial failure.
    if (failed.length < tags.length) onDeleted()

    if (failed.length === 0) {
      setError(null)
      onOpenChange(false)
      return
    }
    setError(
      `Could not delete ${failed.length === tags.length ? "the agent" : `tag${failed.length > 1 ? "s" : ""} ${failed.join(", ")}`}: ` +
        describeError(firstError, "unknown error"),
    )
  }

  const name = agent?.agent.name
  return (
    <Dialog open={!!agent} onOpenChange={(open) => !open && close()}>
      <DialogContent onClose={close}>
        <DialogHeader>
          <DialogTitle>Delete agent</DialogTitle>
          <DialogDescription>
            Delete <strong>{name}</strong> from the catalog
            {tags.length > 1 ? ` (${tags.length} versions)` : ""}?
          </DialogDescription>
        </DialogHeader>

        <p className="text-sm text-muted-foreground">
          This removes the catalog entry only. Deployments of this agent keep running until you
          remove them on the Deployed page, and the container image is not deleted.
        </p>

        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}

        <div className="flex justify-end gap-2 pt-1">
          <Button type="button" variant="outline" onClick={close} disabled={deleting}>
            Cancel
          </Button>
          <Button type="button" variant="destructive" onClick={confirm} disabled={deleting}>
            {deleting ? (
              <>
                <Loader2 className="h-4 w-4 mr-2 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                Deleting&hellip;
              </>
            ) : (
              <>
                <Trash2 className="h-3.5 w-3.5 mr-1.5" aria-hidden="true" />
                Delete
              </>
            )}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
