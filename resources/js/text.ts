/** Returns the text of an HTML fragment, without its tags and with its entities decoded. */
export function htmlToText(html: string): string {
    return new DOMParser().parseFromString(html, 'text/html').body.textContent ?? '';
}
