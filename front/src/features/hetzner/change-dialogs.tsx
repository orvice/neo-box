import {
  ConfirmChangeDialog,
  FormDialog,
} from '@/features/cloudflare/manage-dialogs'

type FormProps = Parameters<typeof FormDialog>[0]
type ConfirmProps = Parameters<typeof ConfirmChangeDialog>[0]

/** The shared change dialogs, worded for Hetzner Cloud. */
export function HetznerFormDialog(props: Omit<FormProps, 'provider'>) {
  return <FormDialog {...props} provider='Hetzner' />
}

export function HetznerConfirmDialog(props: Omit<ConfirmProps, 'provider'>) {
  return <ConfirmChangeDialog {...props} provider='Hetzner' />
}
