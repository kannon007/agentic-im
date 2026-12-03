/// Protocol & UI domain models aligned with `protocol/*.schema.json`
/// and `server/internal/domain/types.go`.
library;

import '../services/playable_html_sanitizer.dart';

part 'actor_models.dart';
part 'app_models.dart';
part 'message_models.dart';
part 'room_models.dart';

/// Returns a crisp single-character avatar initial for [name], uppercasing ASCII a-z.
String avatarInitialForName(String name) {
  final trimmed = name.trim();
  if (trimmed.isEmpty) return '?';
  final firstRune = trimmed.runes.first;
  final ch = String.fromCharCode(firstRune);
  if (firstRune >= 0x61 && firstRune <= 0x7A) {
    return ch.toUpperCase();
  }
  return ch;
}

/// Deterministically maps an actor ID to one of the theme's 5 avatar color classes.
String avatarClassForActorId(String id) {
  const palette = <String>['blue', 'violet', 'teal', 'amber', 'slate'];
  var sum = 0;
  for (final code in id.codeUnits) {
    sum += code;
  }
  return palette[sum % palette.length];
}

Map<String, dynamic> _deepCopyJsonMap(Map<dynamic, dynamic> raw) {
  final out = <String, dynamic>{};
  for (final entry in raw.entries) {
    out[entry.key.toString()] = _deepCopyJsonValue(entry.value);
  }
  return out;
}

dynamic _deepCopyJsonValue(dynamic value) {
  if (value is Map) {
    return _deepCopyJsonMap(value);
  }
  if (value is List) {
    return value.map(_deepCopyJsonValue).toList();
  }
  return value;
}
