import {
  BookOpen,
  Eye,
  FileText,
  FolderOpen,
  Plus,
  Trash,
  UploadSimple,
  X,
} from "@phosphor-icons/react"
import { useCallback, useRef, useState, type ChangeEvent } from "react"
import { useTranslation } from "react-i18next"
import { api, apiErrorMessage, type Skill } from "../../api"
import { Button } from "../../components/ui/button"
import { ConfirmDialog } from "../../components/ui/confirm-dialog"
import { Modal } from "../../components/ui/dialog"
import { EmptyState } from "../../components/ui/empty-state"
import { ErrorState } from "../../components/ui/error-state"
import { Field } from "../../components/ui/field"
import { Skeleton } from "../../components/ui/skeleton"
import { AppSwitch } from "../../components/ui/switch"
import { Textarea } from "../../components/ui/textarea"
import { AppTooltip } from "../../components/ui/tooltip"
import { useAsyncData } from "../../hooks/useAsyncData"
import { useToast } from "../../hooks/useToast"

interface PendingFile {
  path: string
  content: string
  size: number
}

interface UploadForm {
  markdown: string
  files: PendingFile[]
}

const emptyUpload: UploadForm = { markdown: "", files: [] }

// Skills are text. A file that is not valid UTF-8 is skipped rather than sent
// with replacement characters.
async function readText(file: File): Promise<string | null> {
  try {
    const buffer = await file.arrayBuffer()
    return new TextDecoder("utf-8", { fatal: true }).decode(buffer)
  } catch {
    return null
  }
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  return `${(bytes / 1024).toFixed(1)} KB`
}

function SkillDetail({ id }: { id: string }) {
  const { t } = useTranslation()
  const skill = useAsyncData<Skill>(
    useCallback(() => api(`/skills/${id}`) as Promise<Skill>, [id]),
    [id]
  )
  if (skill.loading && !skill.data) return <Skeleton className="h-40" />
  if (skill.error || !skill.data) {
    return <ErrorState message={skill.error ?? ""} onRetry={skill.refetch} />
  }
  const data = skill.data
  return (
    <div className="space-y-4">
      <p className="text-[13px] text-ink-secondary">{data.description}</p>
      <div className="space-y-1.5">
        <p className="text-xs font-medium text-ink-tertiary">
          {t("tools.skills.instructions")}
        </p>
        <pre className="max-h-[50vh] overflow-auto rounded-md bg-subtle px-3 py-2.5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-ink">
          {data.body}
        </pre>
      </div>
      <div className="space-y-1.5">
        <p className="text-xs font-medium text-ink-tertiary">
          {t("tools.skills.referenceFiles")}
        </p>
        {data.files.length === 0 ? (
          <p className="text-xs text-ink-tertiary">
            {t("tools.skills.noReferenceFiles")}
          </p>
        ) : (
          <ul className="space-y-1">
            {data.files.map((file) => (
              <li
                key={file.path}
                className="flex items-center justify-between gap-3 text-xs"
              >
                <span className="font-mono break-all text-ink">
                  {file.path}
                </span>
                <span className="shrink-0 text-ink-tertiary">
                  {formatSize(file.size)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

export default function SkillsPanel() {
  const { t } = useTranslation()
  const toast = useToast()

  const skills = useAsyncData<Skill[]>(
    useCallback(() => api("/skills") as Promise<Skill[]>, [])
  )

  const [uploadOpen, setUploadOpen] = useState(false)
  const [form, setForm] = useState<UploadForm>(emptyUpload)
  const [uploading, setUploading] = useState(false)
  const [discardOpen, setDiscardOpen] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [viewTarget, setViewTarget] = useState<Skill | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Skill | null>(null)
  const [deleting, setDeleting] = useState(false)

  const folderRef = useRef<HTMLInputElement | null>(null)
  const skillFileRef = useRef<HTMLInputElement>(null)
  const extraFilesRef = useRef<HTMLInputElement>(null)

  const dirty = form.markdown.trim() !== "" || form.files.length > 0

  function openUpload() {
    setForm(emptyUpload)
    setUploadOpen(true)
  }

  function requestClose() {
    if (uploading) return
    if (dirty) {
      setDiscardOpen(true)
      return
    }
    setUploadOpen(false)
  }

  function mergeFiles(current: PendingFile[], added: PendingFile[]) {
    const byPath = new Map(current.map((f) => [f.path, f]))
    for (const file of added) byPath.set(file.path, file)
    return [...byPath.values()].sort((a, b) => a.path.localeCompare(b.path))
  }

  async function onFolder(e: ChangeEvent<HTMLInputElement>) {
    const list = Array.from(e.target.files ?? [])
    e.target.value = ""
    if (list.length === 0) return
    let markdown: string | null = null
    const files: PendingFile[] = []
    let skipped = 0
    for (const file of list) {
      const parts = (file.webkitRelativePath || file.name).split("/")
      const relative = parts.length > 1 ? parts.slice(1) : parts
      if (relative.some((part) => part.startsWith("."))) continue
      const path = relative.join("/")
      const text = await readText(file)
      if (text === null) {
        skipped++
        continue
      }
      if (path.toLowerCase() === "skill.md") markdown = text
      else files.push({ path, content: text, size: file.size })
    }
    if (markdown === null) {
      toast.error(t("tools.skills.noSkillFile"))
      return
    }
    setForm({ markdown, files: mergeFiles([], files) })
    if (skipped > 0) toast.info(t("tools.skills.skipped", { count: skipped }))
  }

  async function onSkillFile(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ""
    if (!file) return
    const text = await readText(file)
    if (text === null) {
      toast.error(t("tools.skills.notText"))
      return
    }
    setForm((f) => ({ ...f, markdown: text }))
  }

  async function onExtraFiles(e: ChangeEvent<HTMLInputElement>) {
    const list = Array.from(e.target.files ?? [])
    e.target.value = ""
    const added: PendingFile[] = []
    let skipped = 0
    for (const file of list) {
      const text = await readText(file)
      if (text === null) {
        skipped++
        continue
      }
      added.push({ path: file.name, content: text, size: file.size })
    }
    setForm((f) => ({ ...f, files: mergeFiles(f.files, added) }))
    if (skipped > 0) toast.info(t("tools.skills.skipped", { count: skipped }))
  }

  async function upload() {
    if (!form.markdown.trim()) {
      toast.error(t("tools.skills.markdownRequired"))
      return
    }
    setUploading(true)
    try {
      const skill = (await api("/skills", {
        method: "POST",
        body: {
          markdown: form.markdown,
          files: form.files.map(({ path, content }) => ({ path, content })),
        },
      })) as Skill
      toast.success(
        skill.version > 1
          ? t("tools.skills.replaced", {
              name: skill.name,
              version: skill.version,
            })
          : t("tools.skills.uploaded", { name: skill.name })
      )
      setUploadOpen(false)
      skills.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setUploading(false)
    }
  }

  async function setEnabled(skill: Skill, enabled: boolean) {
    setBusyId(skill.id)
    try {
      await api(`/skills/${skill.id}`, { method: "PATCH", body: { enabled } })
      skills.refetch()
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
      await api(`/skills/${deleteTarget.id}`, { method: "DELETE" })
      toast.success(t("tools.skills.deleted"))
      setDeleteTarget(null)
      skills.refetch()
    } catch (e) {
      toast.error(apiErrorMessage(e, t("tools.operationFailed")))
    } finally {
      setDeleting(false)
    }
  }

  const uploadButton = (
    <Button size="sm" onClick={openUpload}>
      <Plus size={13} />
      {t("tools.skills.upload")}
    </Button>
  )

  return (
    <div className="space-y-4">
      {skills.loading && !skills.data ? (
        <div className="space-y-2">
          <Skeleton className="h-12" />
          <Skeleton className="h-12" />
        </div>
      ) : skills.error ? (
        <ErrorState message={skills.error} onRetry={skills.refetch} />
      ) : !skills.data || skills.data.length === 0 ? (
        <EmptyState
          icon={<BookOpen size={18} />}
          title={t("tools.skills.empty")}
          description={t("tools.skills.emptyHint")}
          action={uploadButton}
        />
      ) : (
        <>
          <div className="flex justify-end">{uploadButton}</div>
          <div className="animate-fade-in overflow-x-auto">
            <table className="w-full min-w-[720px] border-collapse">
              <thead>
                <tr className="border-b border-hairline text-left">
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.skills.name")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.skills.description")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.skills.files")}
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium text-ink-tertiary">
                    {t("tools.skills.version")}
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
                {skills.data.map((skill) => (
                  <tr
                    key={skill.id}
                    className="border-b border-hairline transition-colors last:border-0 hover:bg-subtle/60"
                  >
                    <td className="px-3 py-2.5">
                      <button
                        type="button"
                        onClick={() => setViewTarget(skill)}
                        className="text-left font-mono text-[13px] font-medium text-ink hover:text-primary"
                      >
                        {skill.name}
                      </button>
                    </td>
                    <td className="max-w-[320px] px-3 py-2.5">
                      <span className="line-clamp-2 text-xs text-ink-secondary">
                        {skill.description}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 text-xs text-ink-secondary">
                      {skill.files.length}
                    </td>
                    <td className="px-3 py-2.5 font-mono text-xs text-ink-secondary">
                      v{skill.version}
                    </td>
                    <td className="px-3 py-2.5">
                      <AppSwitch
                        checked={skill.enabled}
                        disabled={busyId === skill.id}
                        onCheckedChange={(v) => void setEnabled(skill, v)}
                      />
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="flex items-center justify-end gap-1">
                        <AppTooltip content={t("tools.skills.view")}>
                          <button
                            type="button"
                            onClick={() => setViewTarget(skill)}
                            aria-label={t("tools.skills.view")}
                            className="flex size-[40px] items-center justify-center rounded-md text-ink-tertiary transition-colors hover:bg-subtle hover:text-ink md:size-8"
                          >
                            <Eye size={14} />
                          </button>
                        </AppTooltip>
                        <AppTooltip content={t("common.delete")}>
                          <button
                            type="button"
                            onClick={() => setDeleteTarget(skill)}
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
        open={uploadOpen}
        onClose={requestClose}
        title={t("tools.skills.upload")}
        size="lg"
        footer={
          <>
            <Button variant="ghost" onClick={requestClose} disabled={uploading}>
              {t("common.cancel")}
            </Button>
            <Button disabled={uploading} onClick={() => void upload()}>
              <UploadSimple size={14} />
              {uploading ? t("common.saving") : t("tools.skills.uploadAction")}
            </Button>
          </>
        }
      >
        <div className="space-y-5">
          <div className="flex flex-wrap gap-2">
            <Button
              variant="secondary"
              size="sm"
              onClick={() => folderRef.current?.click()}
            >
              <FolderOpen size={14} />
              {t("tools.skills.chooseFolder")}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => skillFileRef.current?.click()}
            >
              <FileText size={14} />
              {t("tools.skills.chooseFile")}
            </Button>
            <input
              ref={(el) => {
                folderRef.current = el
                el?.setAttribute("webkitdirectory", "")
              }}
              type="file"
              multiple
              className="sr-only"
              tabIndex={-1}
              aria-hidden
              onChange={(e) => void onFolder(e)}
            />
            <input
              ref={skillFileRef}
              type="file"
              accept=".md,text/markdown,text/plain"
              className="sr-only"
              tabIndex={-1}
              aria-hidden
              onChange={(e) => void onSkillFile(e)}
            />
            <input
              ref={extraFilesRef}
              type="file"
              multiple
              className="sr-only"
              tabIndex={-1}
              aria-hidden
              onChange={(e) => void onExtraFiles(e)}
            />
          </div>

          <Field
            label={`${t("tools.skills.markdown")} *`}
            hint={t("tools.skills.markdownHint")}
          >
            <Textarea
              value={form.markdown}
              onChange={(e) =>
                setForm((f) => ({ ...f, markdown: e.target.value }))
              }
              placeholder={
                "---\nname: weekly-review\ndescription: …\n---\n" +
                t("tools.skills.markdownPlaceholder")
              }
              rows={12}
              spellCheck={false}
              className="font-mono text-xs md:text-xs"
            />
          </Field>

          <div className="space-y-2">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] font-medium text-ink">
                {t("tools.skills.referenceFiles")}
              </span>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => extraFilesRef.current?.click()}
              >
                <Plus size={13} />
                {t("tools.skills.addFiles")}
              </Button>
            </div>
            {form.files.length === 0 ? (
              <p className="text-xs text-ink-tertiary">
                {t("tools.skills.noReferenceFiles")}
              </p>
            ) : (
              <ul className="divide-y divide-hairline rounded-md bg-subtle/60">
                {form.files.map((file) => (
                  <li
                    key={file.path}
                    className="flex items-center justify-between gap-3 py-1 pr-1 pl-3 text-xs"
                  >
                    <span className="min-w-0 font-mono break-all text-ink">
                      {file.path}
                    </span>
                    <span className="flex shrink-0 items-center gap-1 text-ink-tertiary">
                      {formatSize(file.size)}
                      <button
                        type="button"
                        onClick={() =>
                          setForm((f) => ({
                            ...f,
                            files: f.files.filter((x) => x.path !== file.path),
                          }))
                        }
                        aria-label={t("tools.skills.removeFile")}
                        className="flex size-[36px] items-center justify-center rounded-md transition-colors hover:bg-subtle hover:text-ink md:size-7"
                      >
                        <X size={13} />
                      </button>
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <p className="text-xs text-ink-tertiary">
              {t("tools.skills.limits")}
            </p>
          </div>
        </div>
      </Modal>

      <Modal
        open={viewTarget !== null}
        onClose={() => setViewTarget(null)}
        title={viewTarget?.name ?? ""}
        size="lg"
      >
        {viewTarget && <SkillDetail id={viewTarget.id} />}
      </Modal>

      <ConfirmDialog
        open={deleteTarget !== null}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => void confirmDelete()}
        title={t("tools.skills.deleteTitle")}
        description={
          deleteTarget
            ? t("tools.skills.deleteConfirm", { name: deleteTarget.name })
            : ""
        }
        confirmLabel={t("common.delete")}
        loading={deleting}
        danger
      />

      <ConfirmDialog
        open={discardOpen}
        onClose={() => setDiscardOpen(false)}
        onConfirm={() => {
          setDiscardOpen(false)
          setUploadOpen(false)
        }}
        title={t("bots.unsaved")}
        confirmLabel={t("common.confirm")}
      />
    </div>
  )
}
