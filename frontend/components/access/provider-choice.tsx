import { useAuthConfig } from "@/components/auth/use-auth-config";
import { MultiSelect } from "@/components/ui/select";

/** Nothing to choose as long as there is only one provider. */
export function ProviderChoice({ values, onChange }: { values: string[]; onChange: (values: string[]) => void }) {
  const providers = useAuthConfig()?.providers ?? [];
  if (providers.length < 2 && values.length === 0) {
    return null;
  }
  return (
    <MultiSelect
      label="Providers"
      placeholder="All"
      options={providers.map((provider) => ({ value: String(provider.id), label: provider.name }))}
      nameOf={(value) => `Provider ${value}, turned off`}
      values={values}
      onChange={onChange}
    />
  );
}
