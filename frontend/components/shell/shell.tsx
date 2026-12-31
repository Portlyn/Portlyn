"use client";

import {
  IconDots,
  IconDownload,
  IconHome,
  IconLayoutGrid,
  IconList,
  IconLogout,
  IconMoon,
  IconSearch,
  IconServer2,
  IconSettings,
  IconShieldLock,
  IconSitemap,
  IconSun,
  IconUsers,
  IconWorld
} from "@tabler/icons-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { type ReactElement, type ReactNode, useCallback, useEffect, useState } from "react";

import { PlainShell } from "@/components/shell/plain-shell";
import { LockdownBanner } from "@/components/lockdown/lockdown-banner";
import { Search, useSearchShortcut } from "@/components/shell/search";
import { UpdateNotice, useUpdateStatus } from "@/components/shell/update-notice";
import { Button } from "@/components/ui/button";
import { Menu, type MenuEntry } from "@/components/ui/menu";
import { useT } from "@/lib/language";
import { homeFor, normalizePath, type Section, sectionOf, sections } from "@/lib/navigation";
import { applyTheme, readTheme, type ThemeChoice } from "@/lib/theme";
import type { User } from "@/lib/types";
import styles from "./shell.module.css";

const icons: Record<Section["icon"], ReactElement> = {
  overview: <IconHome />,
  services: <IconServer2 />,
  domains: <IconWorld />,
  network: <IconSitemap />,
  access: <IconUsers />,
  logs: <IconList />,
  settings: <IconSettings />
};

function useAccountMenu(logout: () => void, isAdmin: boolean): MenuEntry[] {
  const [theme, setTheme] = useState<ThemeChoice>("dark");
  useEffect(() => setTheme(readTheme()), []);
  const t = useT();
  const next = theme === "light" ? "dark" : "light";
  return [
    isAdmin && { label: "Your apps", icon: <IconLayoutGrid />, href: "/apps" },
    { label: t("account.title"), icon: <IconShieldLock />, href: "/security" },
    {
      label: next === "light" ? t("account.light") : t("account.dark"),
      icon: next === "light" ? <IconSun /> : <IconMoon />,
      onSelect: () => {
        applyTheme(next);
        setTheme(next);
      }
    },
    "line",
    { label: t("account.signOut"), icon: <IconLogout />, onSelect: logout }
  ];
}

function initials(user: User) {
  return (user.display_name || user.username || user.email).slice(0, 2).toUpperCase();
}

export function Shell({ children, user, logout }: { children: ReactNode; user: User; logout: () => void }) {
  const pathname = usePathname();
  const t = useT();
  const path = normalizePath(pathname);
  const current = sectionOf(pathname);
  const isAdmin = user.role === "admin";
  const account = useAccountMenu(logout, isAdmin);
  const update = useUpdateStatus();
  const [updateOpen, setUpdateOpen] = useState(false);
  const [searching, setSearching] = useState(false);
  const search = useCallback(() => setSearching(true), []);
  // The start page has a search of its own.
  useSearchShortcut(search, isAdmin && path !== "/apps");
  const tabs = current?.pages.some((page) => page.href === path) ? current.pages : [];

  const link = (section: Section) => (
    <Link key={section.label} href={section.pages[0].href} aria-current={section === current ? "page" : undefined} title={section.label}>
      {icons[section.icon]}
      <span>{section.label}</span>
    </Link>
  );
  const more: MenuEntry[] = [
    { label: "Search", icon: <IconSearch />, onSelect: search },
    ...sections
      .filter((section) => !section.phone)
      .map((section) => ({ label: section.label, icon: icons[section.icon], href: section.pages[0].href })),
    update && { label: `Update to ${update.latest_version}`, icon: <IconDownload />, onSelect: () => setUpdateOpen(true) },
    "line",
    ...account
  ];

  const accountMenu = (side: "top" | "bottom") => (
    <Menu
      side={side}
      trigger={
        <button type="button" className={styles.user} aria-label={t("account.menu")}>
          <span className={styles.avatar}>{initials(user)}</span>
          <span>
            <span>{user.display_name || user.email}</span>
            <small>{isAdmin ? "Admin" : t("account.role")}</small>
          </span>
        </button>
      }
      entries={account}
    />
  );

  if (!isAdmin) {
    return <PlainShell account={accountMenu("bottom")}>{children}</PlainShell>;
  }

  return (
    <div className={styles.shell}>
      <aside className={styles.sidebar}>
        <Link href={homeFor(user.role)} className={styles.brand}>
          <img src="/logo.svg" alt="" />
          <span>Portlyn</span>
        </Link>
        <button type="button" className={styles.search} onClick={search} title="Search">
          <IconSearch />
          <span>Search</span>
          <kbd>/</kbd>
        </button>
        <nav className={styles.nav} aria-label="Main">
          {sections.map(link)}
        </nav>
        <div className={styles.bottom}>
          {update ? (
            <Button onClick={() => setUpdateOpen(true)} title={`Version ${update.latest_version} is available`}>
              <IconDownload />
              <span>Update</span>
            </Button>
          ) : null}
          {accountMenu("top")}
        </div>
      </aside>

      <main className={styles.main}>
        {tabs.length > 1 ? (
          <div className={styles.top}>
            <nav className={styles.tabs} aria-label={current?.label}>
              {tabs.map((page) => (
                <Link key={page.href} href={page.href} aria-current={page.href === path ? "page" : undefined}>
                  {page.label}
                </Link>
              ))}
            </nav>
          </div>
        ) : null}
        {isAdmin ? <LockdownBanner /> : null}
        <div className={styles.content}>{children}</div>
      </main>

      <nav className={styles.phone} aria-label="Main">
        {sections.filter((section) => section.phone).map(link)}
        <Menu
          side="top"
          trigger={
            <button type="button">
              <IconDots />
              <span>More</span>
            </button>
          }
          entries={more}
        />
      </nav>

      <Search open={searching} onClose={() => setSearching(false)} />
      {update ? <UpdateNotice status={update} open={updateOpen} onClose={() => setUpdateOpen(false)} /> : null}
    </div>
  );
}
