import 'package:flutter/services.dart';

Future<bool> platformCopyTextToClipboard(String text) async {
  try {
    await Clipboard.setData(ClipboardData(text: text));
    return true;
  } catch (_) {
    return false;
  }
}

void platformReplaceBrowserUrlCleanJoinParam() {}
