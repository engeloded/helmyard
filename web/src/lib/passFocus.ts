/** passFocus goes on with the button that takes the place of the one just pressed, for the keys not to
 *  begin at the top of the page. A focus that is somewhere stays there. */
export function passFocus(selector: string) {
  requestAnimationFrame(() => {
    if (document.activeElement === document.body) document.querySelector<HTMLElement>(selector)?.focus()
  })
}
