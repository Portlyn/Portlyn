import {
  IconAnchor,
  IconAxe,
  IconBackpack,
  IconBat,
  IconBell,
  IconBiohazard,
  IconBook2,
  IconBooks,
  IconBowlSpoon,
  IconBuildingFactory2,
  IconCampfire,
  IconChartBar,
  IconCloudDownload,
  IconCrosshair,
  IconCube,
  IconDatabase,
  IconDeviceGamepad2,
  IconDeviceDesktop,
  IconDiamond,
  IconEgg,
  IconFileText,
  IconFingerprint,
  IconFlame,
  IconFolder,
  IconHelicopter,
  IconMessageChatbot,
  IconMist,
  IconMovie,
  IconMusic,
  IconNotes,
  IconPaw,
  IconPhoto,
  IconPick,
  IconPlanet,
  IconPuzzle,
  IconRss,
  IconSearch,
  IconShieldLock,
  IconSkull,
  IconSnowflake,
  IconSubtitles,
  IconSword,
  IconTarget,
  IconTool,
  IconTractor,
  IconTrain,
  IconTree,
  IconVinyl,
  IconWand,
  type TablerIcon
} from "@tabler/icons-react";

import { knownName } from "@/lib/known-name";

export interface AppSymbol {
  icon: TablerIcon;
  color: string;
}

/** Games and apps whose logo is missing from Simple Icons get a symbol instead, the logos themselves are not free to use. */
const symbols: Record<string, AppSymbol> = {
  "7daystodie": { icon: IconBiohazard, color: "#8f2f22" },
  abioticfactor: { icon: IconPuzzle, color: "#2f6f73" },
  arkascended: { icon: IconEgg, color: "#2c6e7f" },
  arkevolved: { icon: IconEgg, color: "#2c6e7f" },
  arma3: { icon: IconHelicopter, color: "#5a6b3b" },
  conanexiles: { icon: IconSword, color: "#8a4b23" },
  corekeeper: { icon: IconDiamond, color: "#3b5fa8" },
  dontstarvetogether: { icon: IconCampfire, color: "#7a4a2a" },
  enshrouded: { icon: IconMist, color: "#4a6a8a" },
  factorio: { icon: IconBuildingFactory2, color: "#b35c1e" },
  garrysmod: { icon: IconTool, color: "#1a72c4" },
  hytale: { icon: IconCube, color: "#2f74a8" },
  icarus: { icon: IconPlanet, color: "#a8542a" },
  left4dead2: { icon: IconSkull, color: "#4f6b2c" },
  luanti: { icon: IconPick, color: "#3f7d4a" },
  minecraft: { icon: IconPick, color: "#4c8a34" },
  minetest: { icon: IconPick, color: "#3f7d4a" },
  necesse: { icon: IconAnchor, color: "#2f7a6b" },
  openttd: { icon: IconTrain, color: "#3a6aa5" },
  palworld: { icon: IconPaw, color: "#1f86a8" },
  projectzomboid: { icon: IconBackpack, color: "#7d2a2a" },
  rust: { icon: IconFlame, color: "#b7402a" },
  satisfactory: { icon: IconBuildingFactory2, color: "#c4682b" },
  sonsoftheforest: { icon: IconTree, color: "#2f5d3a" },
  spaceengineers: { icon: IconPlanet, color: "#38507d" },
  stardewvalley: { icon: IconTractor, color: "#4d8a3c" },
  teamfortress2: { icon: IconTarget, color: "#a34a28" },
  terraria: { icon: IconTree, color: "#3a7d3f" },
  unturned: { icon: IconCrosshair, color: "#4b7a35" },
  valheim: { icon: IconAxe, color: "#3d5a80" },
  vintagestory: { icon: IconSnowflake, color: "#5e6f52" },
  vrising: { icon: IconBat, color: "#7a1f3a" },

  authelia: { icon: IconShieldLock, color: "#2f55a8" },
  bazarr: { icon: IconSubtitles, color: "#7b3fa0" },
  crafty: { icon: IconPick, color: "#4c8a34" },
  dozzle: { icon: IconNotes, color: "#1f7a5c" },
  filebrowser: { icon: IconFolder, color: "#2476b8" },
  gotify: { icon: IconBell, color: "#2f7fb8" },
  guacamole: { icon: IconDeviceDesktop, color: "#5a7d2a" },
  jackett: { icon: IconSearch, color: "#8a5a2b" },
  jellyseerr: { icon: IconMovie, color: "#5b4bc4" },
  jellystat: { icon: IconChartBar, color: "#5b4bc4" },
  kavita: { icon: IconBook2, color: "#3a8a63" },
  komga: { icon: IconBook2, color: "#1f6fa8" },
  librechat: { icon: IconMessageChatbot, color: "#2a7f8f" },
  lidarr: { icon: IconVinyl, color: "#1f7f4c" },
  linkwarden: { icon: IconBooks, color: "#1f6fb0" },
  memos: { icon: IconNotes, color: "#3f7d6a" },
  miniflux: { icon: IconRss, color: "#b8601f" },
  navidrome: { icon: IconMusic, color: "#0f6fc4" },
  nocodb: { icon: IconDatabase, color: "#3b55c0" },
  nzbget: { icon: IconCloudDownload, color: "#2f7a3f" },
  openwebui: { icon: IconMessageChatbot, color: "#3f3f46" },
  overseerr: { icon: IconMovie, color: "#5b4bc4" },
  photoprism: { icon: IconPhoto, color: "#5a55b8" },
  pocketid: { icon: IconFingerprint, color: "#3f3f46" },
  prowlarr: { icon: IconSearch, color: "#b8571f" },
  readarr: { icon: IconBook2, color: "#8f2f2f" },
  romm: { icon: IconDeviceGamepad2, color: "#5a3fa8" },
  sabnzbd: { icon: IconCloudDownload, color: "#a87a10" },
  seerr: { icon: IconMovie, color: "#5b4bc4" },
  stirlingpdf: { icon: IconFileText, color: "#a83232" },
  tandoor: { icon: IconBowlSpoon, color: "#a8672a" },
  tautulli: { icon: IconChartBar, color: "#a8701a" },
  wizarr: { icon: IconWand, color: "#b0394f" },
  zomboid: { icon: IconBackpack, color: "#7d2a2a" }
};

const names = Object.keys(symbols).sort((a, b) => b.length - a.length);
/** These are also part of other words. */
const exact = new Set(["rust", "memos", "romm", "icarus"]);

export function findAppSymbol(hint: string | undefined): AppSymbol | null {
  const name = knownName(names, hint);
  if (!name || (exact.has(name) && !(hint ?? "").toLowerCase().split(/[^a-z0-9]+/).includes(name))) {
    return null;
  }
  return symbols[name];
}
