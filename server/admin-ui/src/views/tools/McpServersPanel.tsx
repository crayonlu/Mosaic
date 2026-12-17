import {
  ArrowClockwise,
  PencilSimple,
  Plug,
  Plus,
  Trash,
  X,
} from "@phosphor-icons/react"
import { useCallback, useState } from "react"
import { useTranslation } from "react-i18next"
import {
  api,
  apiErrorMessage,
  type MCPServer,
  type MCPServerRequest,
} from "../../api"
import { Badge } from "../../components/ui/badge"
import { Button } from "../../components/ui/button"
import { ConfirmDialog } from "../../components/ui/confirm-dialog"
import { Modal } from "../../components/ui/dialog"
import { EmptyState } from "../../components/ui/empty-state"
import { ErrorState } from "../../components/ui/error-state"
import { Field } from "../../components/ui/field"
import { Input } from "../../components/ui/input"
import { Skeleton } from "../../components/ui/skeleton"
import { AppSwitch } from "../../components/ui/switch"
import { AppTooltip } from "../../components/ui/tooltip"
import { useAsyncData } from "../../hooks/useAsyncData"
import { useToast } from "../../hooks/useToast"

interface HeaderRow {
  id: number
  name: string
  value: string
}

interface ServerForm {
  name: string
  url: string
  enabled: boolean
  // On edit, stored headers are kept unless the user chooses to replace them.
  replaceHeaders: boolean
  headers: HeaderRow[]
}

let nextRowId = 1
function headerRow(): HeaderRow {
  return { id: nextRowId++, name: "", value: "" }
}

const emptyForm = (): ServerForm => ({
  name: "",
  url: "",
  enabled: true,
  replaceHeaders: true,
  headers: [headerRow()],
})

function ServerStatus({ server }: { server: MCPServer }) {
  const { t } = useTranslation()
  if (!server.enabled) {
    return <Badge variant="neutral">{t("tools.mcp.disabled")}</Badge>
  }
  if (server.lastError) {
    return (
      <AppTooltip content={server.lastError}>
        <span className="inline-flex">
          <Badge variant="error">{t("tools.mcp.error")}</Badge>
        </span>
      </AppTooltip>
    )
  }
  if (server.checkedAt === null) {
    return <Badge variant="neutral">{t("tools.mcp.notChecked")}</Badge>
  }
  return (
    <Badge variant="success">
      {t("tools.mcp.toolCount", { count: server.tools.length })}
    </Badge>
  )
}

export default function McpServersPanel() {
  const { t, i18n } = useTranslation()
  const toast = useToast()

  const servers = useAsyncData<MCPServer[]>(
    useCallback(() => api("/mcp-servers") as Promise<MCPServer[]>, [])
  )

  const [editorOpen, setEditorOpen] = useState(false)
  const [editing, setEditing] = useState<MCPServer | null>(null)
  const [form, setForm] = useState<ServerForm>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<MCPServer | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [toolsTarget, setToolsTarget] = useState<MCPServer | null>(null)

  function openEditor(server: MCPServer | null) {
    setEditing(server)
    setForm(
      server
        ? {
            name: server.name,
            url: server.url,
            enabled: server.enabled,
            replaceHeaders: false,
            headers: [],
          }
        : emptyForm()
    )
    setEditorOpen(true)
  }

  // A check ran when checkedAt moved; report its failure.
  function warnIfCheckFailed(saved: MCPServer, before?: MCPServer | null) {
    const checked =
      saved.checkedAt !== null && saved.checkedAt !== before?.checkedAt
    if (saved.enabled && checked && saved.lastError) {
      toast.warning(t("tools.mcp.checkFailed", { error: saved.lastError }))
      return true
    }
    return false
  }

  async function save() {
    if (!form.name.trim() || !form.url.trim()) {
      toast.error(t("tools.mcp.nameUrlRequired"))
      return
    }
    const body: MCPServerRequest = {
      name: form.name.trim(),
      url: form.url.trim(),
      enabled: form.enabled,
    }
    if (!editing || form.replaceHeaders) {
      const headers: Record<string, string> = {}
      for (const row of form.headers) {
        const name = row.name.trim()
        if (name) headers[name] = row.value
      }
      body.headers = headers
    }
    setSaving(true)
    try {
      const saved = (await api(
        editing ? `/mcp-servers/${editing.id}` : "/mcp-servers",
        { method: editing ? "PUT" : "POST", body }
      )) as MCPServer
      if (!warnIfCheckFailed(saved, editing)) {
        toast.success(editing ? t("tools.mcp.updated") : t("tools.mcp.created"))
      }
      setEditorOpen(false)
      servers.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setSaving(false)
    }
  }

  async function setEnabled(server: MCPServer, enabled: boolean) {
    setBusyId(server.id)
    try {
      const saved = (await api(`/mcp-servers/${server.id}`, {
        method: "PUT",
        body: { enabled },
      })) as MCPServer
      warnIfCheckFailed(saved, server)
      servers.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setBusyId(null)
    }
  }

  async function refresh(server: MCPServer) {
    setBusyId(server.id)
    try {
      const saved = (await api(`/mcp-servers/${server.id}/refresh`, {
        method: "POST",
      })) as MCPServer
      if (saved.lastError) {
        toast.warning(t("tools.mcp.checkFailed", { error: saved.lastError }))
      } else {
        toast.success(t("tools.mcp.refreshed", { count: saved.tools.length }))
      }
      servers.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setBusyId(null)
    }
  }

  async function confirmDelete() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await api(`/mcp-servers/${deleteTarget.id}`, { method: "DELETE" })
      toast.success(t("tools.mcp.deleted"))
      setDeleteTarget(null)
      servers.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setDeleting(false)
    }
  }

  function updateRow(id: number, patch: Partial<HeaderRow>) {
    setForm((f) => ({
      ...f,
      headers: f.headers.map((row) =>
        row.id === id ? { ...row, ...patch } : row
      ),
    }))
  }

  const formatTime = (ms: number) =>
    new Date(ms).toLocaleString(i18n.language === "zh" ? "zh-CN" : "en")

  const addButton = (
    <Button size="sm" onClick={() => openEditor(null)}>
      <Plus size={13} />
      {t("tools.mcp.add")}
    </Button>
  )

  return (
    <div className="space-y-4">
      {servers.loading && !servers.data ? (
        <div className="space-y-2">
          <Skeleton className="h-12" />
          <Skeleton className="h-12" />
        </div>
      ) : servers.error ? (
        <ErrorState message={servers.error} onRetry={servers.refetch} />
      ) : !servers.data || servers.data.length === 0 ? (
        <EmptyState
          icon={<Plug size={18} />}
          title={t("tools.mcp.empty")}
          description={t("tools.mcp.emptyHint")}
          action={addButton}
        />
      ) : (
        <>
          <div className="flex justify-end">{addButton}</div>
          <div className="animate-fade-in overflow-x-auto">
            <table className="w-full min-w-[720px] border-collapse">
              <thead>
                <tr className="border-b border-hairline text-left">
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.mcp.name")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.mcp.url")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.mcp.status")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.enabled")}
                  </th>
                  <th className="px-3 py-2.5 text-right text-xs font-medium text-ink-tertiary">
                    {t("tools.actions")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {servers.data.map((server) => (
                  <tr
                    key={server.id}
                    className="border-b border-hairline transition-colors last:border-0 hover:bg-subtle/60"
                  >
                    <td className="px-3 py-2.5">
                      <button
                        type="button"
                        onClick={() => setToolsTarget(server)}
                        className="text-left text-[13px] font-medium text-ink hover:text-primary"
                      >
                        {server.name}
                      </button>
                      {server.headerNames.length > 0 && (
                        <p className="font-mono text-[11px] text-ink-tertiary">
                          {server.headerNames.join(", ")}
                        </p>
                      )}
                    </td>
                    <td className="max-w-[280px] px-3 py-2.5">
                      <span className="block truncate font-mono text-xs text-ink-secondary">
                        {server.url}
                      </span>
                    </td>
                    <td className="px-3 py-2.5">
                      <ServerStatus server={server} />
                    </td>
                    <td className="px-3 py-2.5">
                      <AppSwitch
                        checked={server.enabled}
                        disabled={busyId === server.id}
                        onCheckedChange={(v) => void setEnabled(server, v)}
                      />
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="flex items-center justify-end gap-1">
                        <AppTooltip content={t("tools.mcp.refresh")}>
                          <button
                            type="button"
                            onClick={() => void refresh(server)}
                            disabled={busyId === server.id || !server.enabled}
                            aria-label={t("tools.mcp.refresh")}
                            className="flex size-[40px] items-center justify-center rounded-md text-ink-tertiary transition-colors hover:bg-subtle hover:text-ink disabled:opacity-40 md:size-8"
                          >
                            <ArrowClockwise
                              size={14}
                              className={
                                busyId === server.id ? "animate-spin" : ""
                              }
                            />
                          </button>
                        </AppTooltip>
                        <AppTooltip content={t("tools.mcp.edit")}>
                          <button
                            type="button"
                            onClick={() => openEditor(server)}
                            aria-label={t("tools.mcp.edit")}
                            className="flex size-[40px] items-center justify-center rounded-md text-ink-tertiary transition-colors hover:bg-subtle hover:text-ink md:size-8"
                          >
                            <PencilSimple size={14} />
                          </button>
                        </AppTooltip>
                        <AppTooltip content={t("common.delete")}>
                          <button
                            type="button"
                            onClick={() => setDeleteTarget(server)}
                            aria-label={t("common.delete")}
                            className="flex size-[40px] items-center justify-center rounded-md text-ink-tertiary transition-colors hover:bg-error/10 hover:text-error md:size-8"
                          >
                            <Trash size={14} />
                          </button>
                        </AppTooltip>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      <Modal
        open={editorOpen}
        onClose={() => !saving && setEditorOpen(false)}
        title={editing ? t("tools.mcp.edit") : t("tools.mcp.add")}
        size="lg"
        footer={
          <>
            <Button
              variant="ghost"
              onClick={() => setEditorOpen(false)}
              disabled={saving}
            >
              {t("common.cancel")}
            </Button>
            <Button disabled={saving} onClick={() => void save()}>
              {saving
                ? t("tools.mcp.connecting")
                : editing
                  ? t("tools.save")
                  : t("tools.mcp.add")}
            </Button>
          </>
        }
      >
        <div className="space-y-5">
          <Field label={`${t("tools.mcp.name")} *`}>
            <Input
              value={form.name}
              onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
              placeholder={t("tools.mcp.namePlaceholder")}
              maxLength={64}
              autoComplete="off"
            />
          </Field>
          <Field
            label={`${t("tools.mcp.url")} *`}
            hint={t("tools.mcp.urlHint")}
          >
            <Input
              value={form.url}
              onChange={(e) => setForm((f) => ({ ...f, url: e.target.value }))}
              placeholder="https://example.com/mcp"
              type="url"
              inputMode="url"
              spellCheck={false}
              autoComplete="off"
            />
          </Field>

          <div className="space-y-2">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] font-medium text-ink">
                {t("tools.mcp.headers")}
              </span>
              {editing && (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() =>
                    setForm((f) => ({
                      ...f,
                      replaceHeaders: !f.replaceHeaders,
                      headers: f.replaceHeaders ? [] : [headerRow()],
                    }))
                  }
                >
                  {form.replaceHeaders
                    ? t("tools.mcp.keepHeaders")
                    : t("tools.mcp.replaceHeaders")}
                </Button>
              )}
            </div>
            {editing && !form.replaceHeaders ? (
              editing.headerNames.length === 0 ? (
                <p className="text-xs text-ink-tertiary">
                  {t("tools.mcp.noStoredHeaders")}
                </p>
              ) : (
                <div className="flex flex-wrap gap-1.5">
                  {editing.headerNames.map((name) => (
                    <Badge key={name} variant="outline">
                      <span className="font-mono">{name}</span>
                    </Badge>
                  ))}
                </div>
              )
            ) : (
              <div className="space-y-2">
                {form.headers.map((row) => (
                  <div key={row.id} className="flex items-center gap-2">
                    <Input
                      aria-label={t("tools.mcp.headerName")}
                      placeholder="Authorization"
                      value={row.name}
                      onChange={(e) =>
                        updateRow(row.id, { name: e.target.value })
                      }
                      className="w-2/5 font-mono"
                      spellCheck={false}
                      autoComplete="off"
                    />
                    <Input
                      aria-label={t("tools.mcp.headerValue")}
                      placeholder={t("tools.mcp.headerValue")}
                      type="password"
                      value={row.value}
                      onChange={(e) =>
                        updateRow(row.id, { value: e.target.value })
                      }
                      className="min-w-0 flex-1 font-mono"
                      autoComplete="new-password"
                    />
                    <button
                      type="button"
                      onClick={() =>
                        setForm((f) => ({
                          ...f,
                          headers: f.headers.filter((r) => r.id !== row.id),
                        }))
                      }
                      aria-label={t("tools.mcp.removeHeader")}
                      className="flex size-[40px] shrink-0 items-center justify-center rounded-md text-ink-tertiary transition-colors hover:bg-subtle hover:text-ink md:size-8"
                    >
                      <X size={14} />
                    </button>
                  </div>
                ))}
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() =>
                    setForm((f) => ({
                      ...f,
                      headers: [...f.headers, headerRow()],
                    }))
                  }
                >
                  <Plus size={13} />
                  {t("tools.mcp.addHeader")}
                </Button>
                {editing &&
                  editing.headerNames.length > 0 &&
                  form.headers.every((r) => !r.name.trim()) && (
                    <p className="text-xs text-warning">
                      {t("tools.mcp.clearHeadersHint")}
                    </p>
                  )}
              </div>
            )}
            <p className="text-xs text-ink-tertiary">
              {t("tools.mcp.headersHint")}
            </p>
          </div>

          <label className="flex cursor-pointer items-center justify-between gap-3">
            <div>
              <span className="text-[13px] font-medium text-ink">
                {t("tools.enabled")}
              </span>
              <p className="text-xs text-ink-tertiary">
                {t("tools.mcp.enabledDesc")}
              </p>
            </div>
            <AppSwitch
              checked={form.enabled}
              onCheckedChange={(v) => setForm((f) => ({ ...f, enabled: v }))}
            />
          </label>
        </div>
      </Modal>

      <Modal
        open={toolsTarget !== null}
        onClose={() => setToolsTarget(null)}
        title={
          toolsTarget
            ? t("tools.mcp.toolsTitle", { name: toolsTarget.name })
            : ""
        }
        size="lg"
      >
        {toolsTarget && (
          <div className="space-y-4">
            <div className="space-y-1">
              <p className="font-mono text-xs break-all text-ink-secondary">
                {toolsTarget.url}
              </p>
              {toolsTarget.checkedAt !== null && (
                <p className="text-xs text-ink-tertiary">
                  {t("tools.mcp.lastChecked", {
                    time: formatTime(toolsTarget.checkedAt),
                  })}
                </p>
              )}
            </div>
            {toolsTarget.lastError && (
              <div className="rounded-md bg-error/10 px-3 py-2 text-xs break-words text-error">
                {toolsTarget.lastError}
              </div>
            )}
            {toolsTarget.tools.length === 0 ? (
              <p className="text-[13px] text-ink-tertiary">
                {t("tools.mcp.noTools")}
              </p>
            ) : (
              <ul className="divide-y divide-hairline">
                {toolsTarget.tools.map((tool) => (
                  <li key={tool.name} className="py-2.5">
                    <p className="font-mono text-[13px] text-ink">
                      {tool.name}
                    </p>
                    {tool.description && (
                      <p className="mt-0.5 text-xs text-ink-secondary">
                        {tool.description}
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </Modal>

      <ConfirmDialog
        open={deleteTarget !== null}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => void confirmDelete()}
        title={t("tools.mcp.deleteTitle")}
        description={
          deleteTarget
            ? t("tools.mcp.deleteConfirm", { name: deleteTarget.name })
            : ""
        }
        confirmLabel={t("common.delete")}
        loading={deleting}
        danger
      />
    </div>
  )
}
