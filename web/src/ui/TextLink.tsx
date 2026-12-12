import type { AnchorHTMLAttributes, Ref } from 'react'
import { createLink, type LinkComponent } from '@tanstack/react-router'
import { cx } from './cx'

function TextAnchor({ className, ref, ...rest }: AnchorHTMLAttributes<HTMLAnchorElement> & { ref?: Ref<HTMLAnchorElement> }) {
  return <a ref={ref} {...rest} className={cx('text-[13px] text-ink-3 transition-colors hover:text-ink', className)} />
}

const RoutedTextAnchor = createLink(TextAnchor)

export const TextLink: LinkComponent<typeof TextAnchor> = (props) => <RoutedTextAnchor {...props} />
