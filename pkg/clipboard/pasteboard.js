function run(argv) {
    ObjC.import('AppKit');
    ObjC.import('Foundation');
    ObjC.import('stdlib');

    const [name, action, limit] = argv;
    const board = name ? $.NSPasteboard.pasteboardWithName(name) : $.NSPasteboard.generalPasteboard;
    const output = action === 'read' ? read(board, Number(limit)) : probe(board);
    if (output) $.NSFileHandle.fileHandleWithStandardOutput.writeData(output);
    // Don't let osascript append a script result to the raw bytes.
    $.exit(0);
}

function probe(board) {
    const types = board.types;
    if (!types || types.isNil()) return;
    if (types.containsObject($.NSPasteboardTypePNG) || types.containsObject($.NSPasteboardTypeTIFF)) {
        return $('image/png').dataUsingEncoding($.NSUTF8StringEncoding);
    }
}

function read(board, maxBytes) {
    // A promised PNG may be unavailable even when advertised.
    const png = board.dataForType($.NSPasteboardTypePNG);
    if (isAvailable(png)) return png;

    const tiff = board.dataForType($.NSPasteboardTypeTIFF);
    if (!isAvailable(tiff)) return;

    const converted = tiffToPNG(tiff);
    if (!isAvailable(converted)) throw Error('TIFF conversion failed');
    return converted;

    function isAvailable(data) {
        if (!data || data.isNil()) return false;
        const size = Number(data.length);
        if (size > maxBytes) throw Error('Clipboard image too large');
        return size > 0;
    }
}

function tiffToPNG(tiff) {
    const bitmap = $.NSBitmapImageRep.imageRepWithData(tiff);
    if (!bitmap || bitmap.isNil()) throw Error('Invalid TIFF');
    return bitmap.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $.NSDictionary.dictionary);
}
