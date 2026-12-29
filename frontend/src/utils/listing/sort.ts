import { getObjectProperty } from "@/utils/browser/object.ts";
import { KIND_ORDER, getKindKey } from "@/utils/files/mimetype.ts";
import type { FileListItem } from "@/types/files.ts";

type SortableItem = Partial<FileListItem>;

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

function compareNames(a: SortableItem, b: SortableItem): number {
  return collator.compare(a.name ?? "", b.name ?? "");
}

function sortValue(item: SortableItem, sortby: string): string | number {
  // duration is stored in metadata
  if (sortby === "duration") {
    return item.metadata?.duration ?? 0;
  }
  return getObjectProperty(item, sortby) as string | number;
}

/** Sorts in place, pinned items always go first */
export function sortedItems<T extends SortableItem>(items: T[] = [], sortby = "name", asc = true): T[] {
  const direction = asc ? 1 : -1;

  return items.sort((a, b) => {
    const aPinned = !!a.pinned;
    if (aPinned !== !!b.pinned) {
      return aPinned ? -1 : 1;
    }

    if (sortby === "name") {
      return direction * compareNames(a, b);
    }

    if (sortby === "kind") {
      const rankDiff = KIND_ORDER.indexOf(getKindKey(a.type)) - KIND_ORDER.indexOf(getKindKey(b.type));
      // names stay ascending inside the same kind
      return rankDiff !== 0 ? direction * rankDiff : compareNames(a, b);
    }

    if (sortby === "created") {
      return direction * ((Date.parse(a.created ?? "") || 0) - (Date.parse(b.created ?? "") || 0));
    }

    const valueA = sortValue(a, sortby);
    const valueB = sortValue(b, sortby);
    if (valueA === valueB) {
      return 0;
    }
    if (asc) {
      return valueA > valueB ? 1 : -1;
    }
    return valueA < valueB ? 1 : -1;
  });
}
