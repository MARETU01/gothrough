import { ReadableStream } from 'node:stream/web';

// The jsdom VM does not inherit Node's Web Streams global.
globalThis.ReadableStream ??= ReadableStream;
