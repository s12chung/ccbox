function run(argv) {
    ObjC.import('AppKit');
    ObjC.import('Foundation');

    const [name, fixture, encodedPNG] = argv;
    if (!name) throw Error('Expected a private pasteboard');
    const board = $.NSPasteboard.pasteboardWithName(name);
    if (fixture === 'Release') return board.releaseGlobally;

    const entries = representations(fixture, encodedPNG);
    publish(board, entries);
    for (const [type, data] of entries) {
        if (!data.isEqualToData(board.dataForType(type))) throw Error('Lost fixture data for ' + ObjC.unwrap(type));
    }
    return ObjC.unwrap(board.name);
}

function publish(board, entries) {
    if (entries.length > 1) {
        // JXA can turn wrapped NSStrings inside a JS array into dictionaries.
        const types = $.NSMutableArray.alloc.init;
        for (const [type] of entries) types.addObject(type);
        board.declareTypesOwner(types, null);
    } else {
        board.clearContents;
    }

    for (const [type, data] of entries) {
        if (!board.setDataForType(data, type)) throw Error('Cannot publish ' + ObjC.unwrap(type));
    }
}

function representations(fixture, encodedPNG) {
    const png = $.NSData.alloc.initWithBase64EncodedStringOptions(encodedPNG, 0);
    const invalid = $.NSMutableData.dataWithLength(8);
    switch (fixture) {
    case 'Empty':
        return [];
    case 'Text':
        return [[$.NSPasteboardTypeString, $('text').dataUsingEncoding($.NSUTF8StringEncoding)]];
    case 'File':
        return [[$.NSPasteboardTypeFileURL, $('file:///tmp/example.png').dataUsingEncoding($.NSUTF8StringEncoding)]];
    case 'PNG':
        return [[$.NSPasteboardTypePNG, png]];
    case 'PreferPNG':
        return [[$.NSPasteboardTypeTIFF, invalid], [$.NSPasteboardTypePNG, png]];
    case 'TIFF':
    case 'EmptyPNGWithTIFF': {
        const tiff = [$.NSPasteboardTypeTIFF, $.NSBitmapImageRep.imageRepWithData(png).TIFFRepresentation];
        return fixture === 'TIFF' ? [tiff] : [tiff, [$.NSPasteboardTypePNG, $.NSData.data]];
    }
    case 'MalformedPNG':
        return [[$.NSPasteboardTypePNG, invalid]];
    case 'MalformedTIFF':
        return [[$.NSPasteboardTypeTIFF, invalid]];
    default:
        throw Error('Unknown fixture');
    }
}
