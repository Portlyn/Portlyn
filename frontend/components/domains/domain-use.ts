import { plural } from "@/components/domains/plural";
import type { Certificate, Domain, Service } from "@/lib/types";

/** What has to go before a domain and what goes with it. */
export function domainUse(
  domain: Pick<Domain, "id"> | null,
  services: Pick<Service, "domain_id">[],
  certificates: Pick<Certificate, "domain_id" | "primary_domain" | "imported">[]
) {
  const own = certificates.filter((item) => item.domain_id === domain?.id);
  const uploaded = own.filter((item) => item.imported).length;
  const running = services.filter((item) => item.domain_id === domain?.id).length;
  const names = own.map((item) => item.primary_domain);
  return {
    usedBy: [running ? plural(running, "service") : "", uploaded ? plural(uploaded, "uploaded certificate") : ""].filter(Boolean).join(" and "),
    goesAlong: names.length > 3 ? `Its ${names.length} certificates` : names.length ? `The ${names.length > 1 ? "certificates" : "certificate"} for ${names.join(", ")}` : ""
  };
}
