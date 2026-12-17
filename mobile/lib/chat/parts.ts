import { apiClient, type ChatMessageMetadata } from '@mosaic/api'
import type { UIMessage } from 'ai'

export interface ChatImage {
  key: string
  uri: string
}

/** Message text; the text of separate agent steps is joined by a blank line. */
export function textOf(message: UIMessage): string {
  const texts: string[] = []
  for (const part of message.parts) {
    if (part.type === 'text' && part.text) texts.push(part.text)
  }
  return texts.join('\n\n')
}

export function reasoningOf(message: UIMessage): string {
  const texts: string[] = []
  for (const part of message.parts) {
    if (part.type === 'reasoning' && part.text) texts.push(part.text)
  }
  return texts.join('\n\n')
}

/** Image attachments; stored parts carry API-relative resource URLs. */
export function imagesOf(message: UIMessage): ChatImage[] {
  const images: ChatImage[] = []
  message.parts.forEach((part, index) => {
    if (part.type === 'file' && part.mediaType.startsWith('image/')) {
      images.push({ key: `${index}:${part.url}`, uri: absoluteUrl(part.url) })
    }
  })
  return images
}

export function absoluteUrl(url: string): string {
  if (/^[a-z][a-z0-9+.-]*:/i.test(url)) return url
  return `${apiClient.getBaseUrl()}${url.startsWith('/') ? '' : '/'}${url}`
}

export function metadataOf(message: UIMessage): ChatMessageMetadata {
  return (message.metadata ?? {}) as ChatMessageMetadata
}

/** Reads the message out of an AI SDK request error, whose text is the server's JSON body. */
export function errorText(error: Error | undefined, fallback: string): string {
  const raw = error?.message?.trim()
  if (!raw) return fallback
  try {
    const body = JSON.parse(raw) as { error?: unknown; message?: unknown }
    if (typeof body.error === 'string' && body.error) return body.error
    if (typeof body.message === 'string' && body.message) return body.message
  } catch {
    // plain-text error
  }
  return raw
}
