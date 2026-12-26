/** Returns the text of an HTML fragment, without its tags and with its entities decoded. */
export function htmlToText(html: string): string {
    return new DOMParser().parseFromString(html, 'text/html').body.textContent ?? '';
}

/** Formats a number of bytes in megabytes, such as "12.5 MB". */
export function megabytes(bytes: number): string {
    return `${(bytes / (1024 * 1024)).toLocaleString(undefined, { maximumFractionDigits: 1 })} MB`;
}
