"use client"

import { useEffect, useRef, useState } from "react"
import { AlertCircle, Bot as BotIcon, Send, User as UserIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import { chatWithDeployment } from "@/lib/admin-api"
import type { FlatDeployment } from "@/lib/deployment-flat"

// Mirrors the server-side limit on the chat request body.
const MAX_MESSAGE_LENGTH = 16000

interface ChatMessage {
  role: "user" | "agent"
  text: string
}

interface AgentChatDialogProps {
  // The agent deployment to talk to. Render with `key={deployment.id}` so a
  // different deployment always starts a fresh conversation.
  deployment: FlatDeployment
  onClose: () => void
}

// errorMessage extracts a human-readable message from whatever the generated
// client throws: an RFC 9457 problem body ({detail, title}), an Error, or a
// bare string.
export function errorMessage(err: unknown): string {
  if (typeof err === "string" && err) return err
  if (err instanceof Error && err.message) return err.message
  if (err && typeof err === "object") {
    const problem = err as { detail?: unknown; title?: unknown; message?: unknown }
    for (const candidate of [problem.detail, problem.message, problem.title]) {
      if (typeof candidate === "string" && candidate) return candidate
    }
  }
  return "Failed to reach the agent"
}

export function AgentChatDialog({ deployment, onClose }: AgentChatDialogProps) {
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [input, setInput] = useState("")
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // The agent's conversation id, echoed back by the server and sent with every
  // later turn so the agent keeps its context.
  const contextId = useRef<string | undefined>(undefined)
  const endRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    // scrollIntoView is not implemented everywhere (e.g. jsdom).
    endRef.current?.scrollIntoView?.({ block: "end" })
  }, [messages, sending, error])

  useEffect(() => {
    // A disabled textarea drops focus; hand it back once the turn finishes.
    if (!sending) inputRef.current?.focus()
  }, [sending])

  const send = async () => {
    const message = input.trim()
    if (!message || sending) return

    setError(null)
    setSending(true)
    setInput("")
    setMessages((prev) => [...prev, { role: "user", text: message }])

    try {
      const { data } = await chatWithDeployment({
        throwOnError: true,
        path: { name: deployment.name },
        query:
          deployment.namespace && deployment.namespace !== "default"
            ? { namespace: deployment.namespace }
            : undefined,
        body: { message, contextId: contextId.current },
      })
      if (data.contextId) contextId.current = data.contextId
      setMessages((prev) => [...prev, { role: "agent", text: data.reply }])
    } catch (err) {
      // Roll the failed turn back so the user can edit and resend it.
      setMessages((prev) => prev.slice(0, -1))
      setInput(message)
      setError(errorMessage(err))
    } finally {
      setSending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent onClose={onClose} className="flex flex-col w-[42rem] max-w-[92vw]">
        <DialogHeader>
          <DialogTitle>Chat with {deployment.serverName}</DialogTitle>
          <DialogDescription>
            Deployment <span className="font-mono">{deployment.name}</span> on {deployment.runtimeId || "unknown"}
          </DialogDescription>
        </DialogHeader>

        <div
          className="h-80 overflow-y-auto rounded-md border bg-background p-3 space-y-3"
          aria-live="polite"
          data-testid="chat-transcript"
        >
          {messages.length === 0 && !sending && (
            <p className="text-sm text-muted-foreground text-center pt-28">
              Send a message to start talking to this agent.
            </p>
          )}
          {messages.map((m, i) => (
            <div key={i} className={`flex gap-2 ${m.role === "user" ? "justify-end" : "justify-start"}`}>
              {m.role === "agent" && <BotIcon className="h-4 w-4 mt-1 shrink-0 text-primary" />}
              <div
                className={`max-w-[80%] whitespace-pre-wrap break-words rounded-md px-3 py-2 text-sm ${
                  m.role === "user" ? "bg-primary text-primary-foreground" : "bg-muted"
                }`}
              >
                {m.text}
              </div>
              {m.role === "user" && <UserIcon className="h-4 w-4 mt-1 shrink-0 text-muted-foreground" />}
            </div>
          ))}
          {sending && (
            <div className="flex gap-2 justify-start">
              <BotIcon className="h-4 w-4 mt-1 shrink-0 text-primary" />
              <div className="rounded-md bg-muted px-3 py-2 text-sm text-muted-foreground">Thinking…</div>
            </div>
          )}
          <div ref={endRef} />
        </div>

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 mt-3 px-3 py-2 bg-destructive/5 border border-destructive/20 rounded-md"
          >
            <AlertCircle className="h-3.5 w-3.5 text-destructive shrink-0 mt-0.5" />
            <p className="text-sm text-destructive break-words">{error}</p>
          </div>
        )}

        <form
          className="flex items-end gap-2 mt-3"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          <Textarea
            ref={inputRef}
            aria-label="Message"
            placeholder="Message the agent…"
            className="min-h-[44px] max-h-32 resize-none"
            rows={2}
            maxLength={MAX_MESSAGE_LENGTH}
            value={input}
            disabled={sending}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault()
                void send()
              }
            }}
          />
          <Button type="submit" size="sm" className="h-9 gap-1" disabled={sending || !input.trim()}>
            <Send className="h-3.5 w-3.5" />
            Send
          </Button>
        </form>
        <p className="mt-1.5 text-xs text-muted-foreground">Enter to send · Shift+Enter for a new line</p>
      </DialogContent>
    </Dialog>
  )
}
