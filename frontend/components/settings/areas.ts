export const areas = [
  { value: "general", label: "General" },
  { value: "https", label: "HTTPS" },
  { value: "sign-in", label: "Sign-in page" },
  { value: "sso", label: "Single sign-on" },
  { value: "codes", label: "Email codes" },
  { value: "email", label: "Email server" },
  { value: "network", label: "Network protection" },
  { value: "requests", label: "Requests and traffic" },
  { value: "tunnel", label: "Tunnel for nodes" },
  { value: "security", label: "Security" }
] as const;

export type Area = (typeof areas)[number]["value"];

export const areaHref = (area: string) => `/settings?area=${area}`;
