import { forwardRef, type ButtonHTMLAttributes } from 'react'
import './Button.css'

export type ButtonKind = 'primary' | 'secondary' | 'danger' | 'plain'

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { kind?: ButtonKind }

/**
 * The action button of the app. `className` is for placement only, the look
 * comes from `kind`. It does not submit a form unless `type="submit"` says so.
 */
export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { kind = 'secondary', className, type = 'button', ...rest }, ref
) {
  return <button ref={ref} type={type} className={['btn', `btn-${kind}`, className].filter(Boolean).join(' ')} {...rest} />
})
