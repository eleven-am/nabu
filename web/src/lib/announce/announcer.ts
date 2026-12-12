import { EventNotifier } from '@eleven-am/notifier'
import { prefersReducedMotion } from '@/ui/motion/reducedMotion'

export interface Announcement {
  id: number
  tone: 'neutral' | 'good' | 'warn'
  text: string
}

interface AnnouncerState {
  current: Announcement | null
  leaving: boolean
}

interface AnnouncerEvents {
  announced: Announcement
}

class AnnouncerNotifier extends EventNotifier<AnnouncerState, AnnouncerEvents> {
  private sequence = 0
  private timer: ReturnType<typeof setTimeout> | null = null

  say(text: string, tone: Announcement['tone'] = 'neutral') {
    this.sequence += 1
    const announcement = { id: this.sequence, tone, text }
    this.updateState({ current: announcement, leaving: false })
    this.emit('announced', announcement)
    if (this.timer !== null) clearTimeout(this.timer)
    this.timer = setTimeout(() => this.dismiss(announcement.id), 3800)
  }

  dismiss(id: number) {
    if (this.state.current?.id !== id) return
    if (prefersReducedMotion()) this.updateState({ current: null, leaving: false })
    else this.updateState({ leaving: true })
  }

  settle(id: number) {
    if (this.state.current?.id === id && this.state.leaving) this.updateState({ current: null, leaving: false })
  }
}

export const announcer = new AnnouncerNotifier({ current: null, leaving: false })
export const useAnnouncement = announcer.createStateHook()
export const useAnnouncerActions = announcer.createActionsHook('say', 'dismiss', 'settle')
