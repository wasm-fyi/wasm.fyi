/**
 * The page-level CSS zoom applied on large displays (see `--zoom` in app.css).
 *
 * Pointer coordinates, `getBoundingClientRect()` and `innerWidth`/`innerHeight`
 * are in screen pixels, while lengths written to an element's style are CSS
 * pixels that the zoom then scales again. Divide screen-pixel positions by this
 * before writing them to `style`.
 */
export function pageZoom(): number {
	if (typeof document === 'undefined') return 1;
	return parseFloat(getComputedStyle(document.documentElement).zoom) || 1;
}
