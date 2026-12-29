const TAP_ZONE_EM = 3;
const HOVER_ZONE_EM = 5;

export interface LeftZoneOptions {
  moveWithSidebar?: boolean;
  sidebarWidthEm?: number;
}

export function getRootEmSize(): number {
  if (typeof document === "undefined") {
    return 16;
  }
  return Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
}

function isInLeftZone(
  clientX: number,
  widthEm: number,
  { moveWithSidebar = false, sidebarWidthEm = 20 }: LeftZoneOptions,
): boolean {
  const emSize = getRootEmSize();
  const start = moveWithSidebar ? sidebarWidthEm * emSize : 0;
  return clientX >= start && clientX <= start + widthEm * emSize;
}

function isInRightZone(clientX: number, widthEm: number): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  return clientX >= window.innerWidth - widthEm * getRootEmSize() && clientX <= window.innerWidth;
}

export function isInLeftNavTapZone(clientX: number, options: LeftZoneOptions = {}): boolean {
  return isInLeftZone(clientX, TAP_ZONE_EM, options);
}

export function isInRightNavTapZone(clientX: number): boolean {
  return isInRightZone(clientX, TAP_ZONE_EM);
}

export function isInLeftNavHoverZone(clientX: number, options: LeftZoneOptions = {}): boolean {
  return isInLeftZone(clientX, HOVER_ZONE_EM, options);
}

export function isInRightNavHoverZone(clientX: number): boolean {
  return isInRightZone(clientX, HOVER_ZONE_EM);
}
