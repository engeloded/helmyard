import { useEffect, useRef, type RefObject } from "react";
import { hasFiles } from "./terminalCopyPaste";

/** Hands over the files dropped on an element. Elsewhere on the page a drop does nothing: the
 *  browser would leave the page to open the file, and a near miss would close the terminal. */
export function useFileDrop(areaRef: RefObject<HTMLElement | null>, onDrop: (data: DataTransfer) => void) {
  const onDropRef = useRef(onDrop);
  useEffect(() => {
    onDropRef.current = onDrop;
  }, [onDrop]);

  useEffect(() => {
    const handle = (event: DragEvent) => {
      const data = event.dataTransfer;
      if (!data || !hasFiles(data)) return;
      event.preventDefault();
      const isInside = event.target instanceof Node && areaRef.current?.contains(event.target);
      if (!isInside) data.dropEffect = "none";
      else if (event.type === "drop") onDropRef.current(data);
    };
    window.addEventListener("dragover", handle);
    window.addEventListener("drop", handle);
    return () => {
      window.removeEventListener("dragover", handle);
      window.removeEventListener("drop", handle);
    };
  }, [areaRef]);
}
