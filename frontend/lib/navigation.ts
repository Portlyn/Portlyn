import type { UserRole } from "@/lib/types";

export interface Section {
  label: string;
  icon: "overview" | "services" | "domains" | "network" | "access" | "logs" | "settings";
  /** The first page is where the main navigation leads. */
  pages: Array<{ label: string; href: string }>;
  /** Shown in the bar at the bottom of a phone, the rest is under "More". */
  phone?: boolean;
}

export const sections: Section[] = [
  { label: "Overview", icon: "overview", pages: [{ label: "Overview", href: "/overview" }], phone: true },
  {
    label: "Services",
    icon: "services",
    pages: [
      { label: "Services", href: "/services" },
      { label: "Ports", href: "/ports" },
      { label: "Groups", href: "/service-groups" },
      { label: "Exposure", href: "/exposure" }
    ],
    phone: true
  },
  {
    label: "Domains",
    icon: "domains",
    pages: [
      { label: "Domains", href: "/domains" },
      { label: "Certificates", href: "/certificates" },
      { label: "DNS providers", href: "/dns-providers" }
    ],
    phone: true
  },
  {
    label: "Network",
    icon: "network",
    pages: [
      { label: "Nodes", href: "/nodes" },
      { label: "Devices", href: "/clients" }
    ]
  },
  {
    label: "Access",
    icon: "access",
    pages: [
      { label: "Users", href: "/users" },
      { label: "Groups", href: "/groups" },
      { label: "Device certificates", href: "/device-certificates" },
      { label: "Networks", href: "/networks" },
      { label: "Tester", href: "/access-tester" }
    ]
  },
  {
    label: "Logs",
    icon: "logs",
    pages: [
      { label: "Requests", href: "/access-log" },
      { label: "Traffic", href: "/traffic" },
      { label: "Audit", href: "/audit-logs" }
    ],
    phone: true
  },
  {
    label: "Settings",
    icon: "settings",
    pages: [
      { label: "Settings", href: "/settings" },
      { label: "API tokens", href: "/api-tokens" },
      { label: "Alerts", href: "/audit-webhooks" },
      { label: "System", href: "/system" }
    ]
  }
];

export function normalizePath(pathname: string) {
  return pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
}

export function sectionOf(pathname: string) {
  const path = normalizePath(pathname);
  return sections.find((section) => section.pages.some((page) => path === page.href || path.startsWith(`${page.href}/`)));
}

export function homeFor(role: UserRole) {
  return role === "admin" ? "/overview" : "/apps";
}
