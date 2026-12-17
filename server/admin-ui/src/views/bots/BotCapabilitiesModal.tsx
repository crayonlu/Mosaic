import { useCallback, useMemo, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { Link } from "react-router-dom"
import {
  api,
  apiErrorMessage,
  type BotCapabilities,
  type BotCapability,
  type BotCapabilityKind,
  type BotData,
} from "../../api"
import { Badge } from "../../components/ui/badge"
import { Button } from "../../components/ui/button"
import { Modal } from "../../components/ui/dialog"
import { ErrorState } from "../../components/ui/error-state"
import { Skeleton } from "../../components/ui/skeleton"
import { AppSwitch } from "../../components/ui/switch"
import { useAsyncData } from "../../hooks/useAsyncData"
import { useToast } from "../../hooks/useToast"

const keyOf = (c: BotCapability) => `${c.kind}:${c.ref}`

function fromKey(key: string): BotCapability {
  const at = key.indexOf(":")
  return { kind: key.slice(0, at) as BotCapabilityKind, ref: key.slice(at + 1) }
}

function sameSet(a: Set<string>, b: Set<string>) {
  return a.size === b.size && [...a].every((k) => b.has(k))
}

function Section({
  title,
  count,
  children,
}: {
  title: string
  count: number
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <section className="space-y-1.5">
      <div className="flex items-center justify-between px-1">
        <h3 className="text-xs font-medium tracking-wider text-ink-tertiary uppercase">
          {title}
        </h3>
        {count > 0 && (
          <span className="text-xs text-ink-tertiary">
            {t("botTools.selectedCount", { count })}
          </span>
        )}
      </div>
      <div className="divide-y divide-hairline rounded-md border border-hairline">
        {children}
      </div>
    </section>
  )
}

function Row({
  title,
  description,
  badge,
  checked,
  onChange,
}: {
  title: ReactNode
  description?: ReactNode
  badge?: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-3 px-3 py-2.5 transition-colors hover:bg-subtle/60">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[13px] font-medium text-ink">{title}</span>
          {badge}
        </div>
        {description && (
          <p className="mt-0.5 text-xs text-ink-tertiary">{description}</p>
        )}
      </div>
      <AppSwitch checked={checked} onCheckedChange={onChange} />
    </label>
  )
}

function EmptyRow({
  text,
  to,
  onNavigate,
}: {
  text: string
  to: string
  onNavigate: () => void
}) {
  const { t } = useTranslation()
  return (
    <div className="flex items-center justify-between gap-3 px-3 py-3 text-xs text-ink-tertiary">
      {text}
      <Link
        to={to}
        onClick={onNavigate}
        className="shrink-0 font-medium text-primary hover:underline"
      >
        {t("botTools.manageLink")}
      </Link>
    </div>
  )
}

interface Props {
  bot: BotData | null
  open: boolean
  onClose: () => void
}

export default function BotCapabilitiesModal({ bot, open, onClose }: Props) {
  const { t } = useTranslation()
  const toast = useToast()
  const botId = bot?.id ?? ""

  const caps = useAsyncData<BotCapabilities | null>(
    useCallback(
      () =>
        botId
          ? (api(`/bots/${botId}/capabilities`) as Promise<BotCapabilities>)
          : Promise.resolve(null),
      [botId]
    ),
    [botId]
  )
  const initial = useMemo(
    () => new Set((caps.data?.selected ?? []).map(keyOf)),
    [caps.data]
  )
  const [edits, setEdits] = useState<Set<string> | null>(null)
  const [saving, setSaving] = useState(false)
  const selected = edits ?? initial
  const dirty = edits !== null && !sameSet(edits, initial)

  function toggle(kind: BotCapabilityKind, ref: string, on: boolean) {
    const next = new Set(selected)
    const key = keyOf({ kind, ref })
    if (on) next.add(key)
    else next.delete(key)
    setEdits(next)
  }

  const countOf = (kind: BotCapabilityKind) =>
    [...selected].filter((k) => k.startsWith(`${kind}:`)).length

  async function save() {
    if (!botId) return
    setSaving(true)
    try {
      await api(`/bots/${botId}/capabilities`, {
        method: "PUT",
        body: { capabilities: [...selected].map(fromKey) },
      })
      toast.success(t("botTools.saved"))
      onClose()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setSaving(false)
    }
  }

  const data = caps.data

  return (
    <Modal
      open={open}
      onClose={() => !saving && onClose()}
      title={bot ? t("botTools.title", { name: bot.name }) : ""}
      description={t("botTools.description")}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={saving}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={saving || !dirty || !data}
            onClick={() => void save()}
          >
            {saving ? t("common.saving") : t("tools.save")}
          </Button>
        </>
      }
    >
      {caps.loading && !data ? (
        <div className="space-y-2">
          <Skeleton className="h-10" />
          <Skeleton className="h-24" />
          <Skeleton className="h-16" />
        </div>
      ) : caps.error || !data ? (
        <ErrorState message={caps.error ?? ""} onRetry={caps.refetch} />
      ) : (
        <div className="space-y-5">
          <Section title={t("botTools.builtins")} count={countOf("builtin")}>
            {data.builtins.map((tool) => (
              <Row
                key={tool.name}
                title={<span className="font-mono">{tool.name}</span>}
                description={t(`botTools.builtin.${tool.name}`, {
                  defaultValue: tool.description,
                })}
                checked={selected.has(
                  keyOf({ kind: "builtin", ref: tool.name })
                )}
                onChange={(on) => toggle("builtin", tool.name, on)}
              />
            ))}
          </Section>

          <Section title={t("botTools.servers")} count={countOf("mcp")}>
            {data.servers.length === 0 ? (
              <EmptyRow
                text={t("botTools.noServers")}
                to="/tools"
                onNavigate={onClose}
              />
            ) : (
              data.servers.map((server) => (
                <Row
                  key={server.id}
                  title={server.name}
                  description={
                    !server.enabled
                      ? t("botTools.disabledHint")
                      : server.lastError
                        ? server.lastError
                        : undefined
                  }
                  badge={
                    !server.enabled ? (
                      <Badge variant="neutral">{t("tools.mcp.disabled")}</Badge>
                    ) : server.lastError ? (
                      <Badge variant="error">{t("tools.mcp.error")}</Badge>
                    ) : (
                      <Badge variant="outline">
                        {t("tools.mcp.toolCount", { count: server.toolCount })}
                      </Badge>
                    )
                  }
                  checked={selected.has(keyOf({ kind: "mcp", ref: server.id }))}
                  onChange={(on) => toggle("mcp", server.id, on)}
                />
              ))
            )}
          </Section>

          <Section title={t("botTools.skills")} count={countOf("skill")}>
            {data.skills.length === 0 ? (
              <EmptyRow
                text={t("botTools.noSkills")}
                to="/tools?tab=skills"
                onNavigate={onClose}
              />
            ) : (
              data.skills.map((skill) => (
                <Row
                  key={skill.id}
                  title={<span className="font-mono">{skill.name}</span>}
                  description={
                    skill.enabled
                      ? skill.description
                      : t("botTools.disabledHint")
                  }
                  badge={
                    !skill.enabled && (
                      <Badge variant="neutral">{t("tools.mcp.disabled")}</Badge>
                    )
                  }
                  checked={selected.has(
                    keyOf({ kind: "skill", ref: skill.id })
                  )}
                  onChange={(on) => toggle("skill", skill.id, on)}
                />
              ))
            )}
          </Section>
        </div>
      )}
    </Modal>
  )
}
