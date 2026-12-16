// temporary file for now (maybe) we will inline/move this once the prompts are in TypeScript

/** Item as seen by the move/copy and drop handlers: a selected entry or the dragged one */
export interface SelectionCandidate {
  source?: string;
  path?: string;
  isDir?: boolean;
  heldSelected?: boolean;
}

/** Props of the move/copy prompt, as passed by the listing and tree drop handlers */
export interface MoveCopyPromptProps {
  items?: SelectionCandidate[];
  item?: SelectionCandidate;
  sourceName?: string;
  path?: string;
  targetPath?: string;
  targetSource?: string;
}

/** One move/copy operation sent to the resources API */
export interface MoveItem {
  from: string;
  fromSource?: string;
  to: string;
  toSource?: string;
  name: string;
  isDir?: boolean;
  itemType?: string;
}
