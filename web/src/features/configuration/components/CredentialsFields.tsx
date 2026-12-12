import { Field, TextInput } from '@/ui/Field'

export interface CredentialsValues {
  appId: string
  pemLoaded: boolean
}

export function CredentialsFields({ values, onAppId, onPem, autoFocus }: { values: CredentialsValues; onAppId: (value: string) => void; onPem: (pem: string) => void; autoFocus?: boolean }) {
  return (
    <>
      <Field label="Application ID" hint="From your application in the Enable Banking control panel.">
        <TextInput value={values.appId} onChange={(event) => onAppId(event.target.value)} spellCheck={false} autoFocus={autoFocus} />
      </Field>
      <Field label="Private key" hint={values.pemLoaded ? 'Key loaded. It is sealed before it is stored.' : 'The .pem file Enable Banking gave you. It is sealed before it is stored.'}>
        <input
          type="file"
          accept=".pem,.key"
          onChange={(event) => void event.target.files?.[0]?.text().then(onPem)}
          className="block w-full py-2 text-[13px] text-ink-2 file:mr-4 file:rounded-full file:border file:border-line-strong file:bg-transparent file:px-3 file:py-1.5 file:text-[12px] file:text-ink"
        />
      </Field>
    </>
  )
}
