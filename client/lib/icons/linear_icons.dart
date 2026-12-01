import 'package:flutter/widgets.dart';

/// Monochrome 1.8px linear vector icon catalog matching `prototypes/open-im-prototype.html`.
/// Never uses raw colored emoji as UI button or chrome icons.
enum LinearIconKind {
  chat,
  assistant,
  search,
  plus,
  back,
  more,
  send,
  at,
  slash,
  reply,
  thumbUp,
  sparkle,
  shield,
  lock,
  link,
  externalLink,
  apps,
  tasks,
  pin,
  split,
  vote,
  image,
  video,
  file,
  smile,
  map,
  close,
  check,
  copy,
  eye,
  eyeOff,
  mic,
  download,
  play,
  stopSquare,
  zoomIn,
  edit,
  undo,
  forward,
  checkSquare,
  arrowDown,
  bell,
  bellOff,
  ban,
  userPlus,
  logOut,
  megaphone,
  code,
  maximize,
  minimize,
}

/// Maps an app template `icon` string from AppSpec to a monochrome [LinearIconKind].
LinearIconKind appLinearIconForKey(String? key) {
  switch (key) {
    case 'tasks':
      return LinearIconKind.tasks;
    case 'pin':
      return LinearIconKind.pin;
    case 'split':
      return LinearIconKind.split;
    case 'vote':
      return LinearIconKind.vote;
    case 'sparkle':
      return LinearIconKind.sparkle;
    case 'map':
      return LinearIconKind.map;
    case 'external_web':
    case 'link':
      return LinearIconKind.link;
    default:
      return LinearIconKind.tasks;
  }
}

/// Renders a crisp monochrome stroke-only vector icon on a 24x24 viewBox.
class LinearIcon extends StatelessWidget {
  const LinearIcon(
    this.kind, {
    super.key,
    this.size = 15,
    this.color = const Color(0xFF6B7280),
    this.strokeWidth = 1.8,
  });

  final LinearIconKind kind;
  final double size;
  final Color color;
  final double strokeWidth;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: size,
      height: size,
      child: CustomPaint(
        painter: _LinearIconPainter(
          kind: kind,
          color: color,
          strokeWidth: strokeWidth,
        ),
      ),
    );
  }
}

class _LinearIconPainter extends CustomPainter {
  const _LinearIconPainter({
    required this.kind,
    required this.color,
    required this.strokeWidth,
  });

  final LinearIconKind kind;
  final Color color;
  final double strokeWidth;

  @override
  void paint(Canvas canvas, Size size) {
    final double scale = size.width / 24.0;
    final Paint paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = strokeWidth * (size.width / 16.0).clamp(0.85, 1.4)
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;

    canvas.save();
    canvas.scale(scale, size.height / 24.0);

    switch (kind) {
      case LinearIconKind.chat:
        final Path p = Path()
          ..moveTo(21, 15)
          ..quadraticBezierTo(21, 17, 19, 17)
          ..lineTo(7, 17)
          ..lineTo(3, 21)
          ..lineTo(3, 5)
          ..quadraticBezierTo(3, 3, 5, 3)
          ..lineTo(19, 3)
          ..quadraticBezierTo(21, 3, 21, 5)
          ..close();
        canvas.drawPath(p, paint);
      case LinearIconKind.assistant:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(3, 8, 18, 12),
            const Radius.circular(3),
          ),
          paint,
        );
        canvas.drawLine(const Offset(12, 2), const Offset(12, 8), paint);
        canvas.drawCircle(const Offset(8.5, 14), 0.7, paint);
        canvas.drawCircle(const Offset(15.5, 14), 0.7, paint);
      case LinearIconKind.search:
        canvas.drawCircle(const Offset(11, 11), 7, paint);
        canvas.drawLine(const Offset(21, 21), const Offset(16.2, 16.2), paint);
      case LinearIconKind.plus:
        canvas.drawLine(const Offset(12, 5), const Offset(12, 19), paint);
        canvas.drawLine(const Offset(5, 12), const Offset(19, 12), paint);
      case LinearIconKind.back:
        final Path p = Path()
          ..moveTo(15, 18)
          ..lineTo(9, 12)
          ..lineTo(15, 6);
        canvas.drawPath(p, paint);
      case LinearIconKind.more:
        canvas.drawCircle(const Offset(5, 12), 1.1, paint);
        canvas.drawCircle(const Offset(12, 12), 1.1, paint);
        canvas.drawCircle(const Offset(19, 12), 1.1, paint);
      case LinearIconKind.send:
        final Path p = Path()
          ..moveTo(22, 2)
          ..lineTo(15, 22)
          ..lineTo(11, 13)
          ..lineTo(2, 9)
          ..close();
        canvas.drawPath(p, paint);
        canvas.drawLine(const Offset(22, 2), const Offset(11, 13), paint);
      case LinearIconKind.at:
        canvas.drawCircle(const Offset(12, 12), 3.6, paint);
        final Path p = Path()
          ..moveTo(15.6, 8.8)
          ..lineTo(15.6, 13.5)
          ..arcToPoint(
            const Offset(20.5, 13.5),
            radius: const Radius.circular(2.4),
            clockwise: false,
          )
          ..lineTo(20.5, 12)
          ..arcToPoint(
            const Offset(16.5, 20),
            radius: const Radius.circular(8.8),
            largeArc: true,
            clockwise: false,
          );
        canvas.drawPath(p, paint);
      case LinearIconKind.slash:
        canvas.drawLine(const Offset(16, 4), const Offset(8, 20), paint);
      case LinearIconKind.reply:
        final Path arrow = Path()
          ..moveTo(9, 14)
          ..lineTo(4, 9)
          ..lineTo(9, 4);
        canvas.drawPath(arrow, paint);
        final Path stem = Path()
          ..moveTo(20, 20)
          ..lineTo(20, 13)
          ..quadraticBezierTo(20, 9, 16, 9)
          ..lineTo(4, 9);
        canvas.drawPath(stem, paint);
      case LinearIconKind.thumbUp:
        canvas.drawLine(const Offset(7, 10), const Offset(7, 21), paint);
        final Path hand = Path()
          ..moveTo(15, 6)
          ..lineTo(14, 10)
          ..lineTo(19.5, 10)
          ..quadraticBezierTo(21.4, 10.2, 21, 12.5)
          ..lineTo(19, 19.5)
          ..quadraticBezierTo(18.6, 21, 17, 21)
          ..lineTo(4, 21)
          ..quadraticBezierTo(2.5, 21, 2.5, 19.5)
          ..lineTo(2.5, 11.5)
          ..quadraticBezierTo(2.5, 10, 4, 10)
          ..lineTo(6.8, 10)
          ..lineTo(12, 2.8)
          ..quadraticBezierTo(15.5, 3.3, 15, 6);
        canvas.drawPath(hand, paint);
      case LinearIconKind.sparkle:
        final Path p = Path()
          ..moveTo(12, 3)
          ..lineTo(10.1, 8.8)
          ..quadraticBezierTo(9.6, 9.7, 8.8, 10.1)
          ..lineTo(3, 12)
          ..lineTo(8.8, 13.9)
          ..quadraticBezierTo(9.7, 14.4, 10.1, 15.2)
          ..lineTo(12, 21)
          ..lineTo(13.9, 15.2)
          ..quadraticBezierTo(14.4, 14.3, 15.2, 13.9)
          ..lineTo(21, 12)
          ..lineTo(15.2, 10.1)
          ..quadraticBezierTo(14.3, 9.6, 13.9, 8.8)
          ..close();
        canvas.drawPath(p, paint);
      case LinearIconKind.shield:
        final Path p = Path()
          ..moveTo(12, 22)
          ..quadraticBezierTo(20, 18, 20, 12)
          ..lineTo(20, 5)
          ..lineTo(12, 2)
          ..lineTo(4, 5)
          ..lineTo(4, 12)
          ..quadraticBezierTo(4, 18, 12, 22)
          ..close();
        canvas.drawPath(p, paint);
        final Path check = Path()
          ..moveTo(9, 12)
          ..lineTo(11, 14)
          ..lineTo(15, 10);
        canvas.drawPath(check, paint);
      case LinearIconKind.lock:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(3, 11, 18, 10),
            const Radius.circular(2),
          ),
          paint,
        );
        final Path shackle = Path()
          ..moveTo(7, 11)
          ..lineTo(7, 7)
          ..arcToPoint(
            const Offset(17, 7),
            radius: const Radius.circular(5),
          )
          ..lineTo(17, 11);
        canvas.drawPath(shackle, paint);
      case LinearIconKind.link:
        final Path p1 = Path()
          ..moveTo(10, 13)
          ..quadraticBezierTo(13.5, 16.5, 17, 13.5)
          ..lineTo(19.5, 11)
          ..quadraticBezierTo(22, 8, 19.5, 5.5)
          ..quadraticBezierTo(17, 3, 14.5, 5.5)
          ..lineTo(13, 7);
        final Path p2 = Path()
          ..moveTo(14, 11)
          ..quadraticBezierTo(10.5, 7.5, 7, 10.5)
          ..lineTo(4.5, 13)
          ..quadraticBezierTo(2, 16, 4.5, 18.5)
          ..quadraticBezierTo(7, 21, 9.5, 18.5)
          ..lineTo(11, 17);
        canvas.drawPath(p1, paint);
        canvas.drawPath(p2, paint);
      case LinearIconKind.externalLink:
        final Path box = Path()
          ..moveTo(18, 13)
          ..lineTo(18, 19)
          ..quadraticBezierTo(18, 21, 16, 21)
          ..lineTo(5, 21)
          ..quadraticBezierTo(3, 21, 3, 19)
          ..lineTo(3, 8)
          ..quadraticBezierTo(3, 6, 5, 6)
          ..lineTo(11, 6);
        canvas.drawPath(box, paint);
        final Path arrow = Path()
          ..moveTo(15, 3)
          ..lineTo(21, 3)
          ..lineTo(21, 9);
        canvas.drawPath(arrow, paint);
        canvas.drawLine(const Offset(10, 14), const Offset(21, 3), paint);
      case LinearIconKind.apps:
        for (final rect in const [
          Rect.fromLTWH(3, 3, 7, 7),
          Rect.fromLTWH(14, 3, 7, 7),
          Rect.fromLTWH(14, 14, 7, 7),
          Rect.fromLTWH(3, 14, 7, 7),
        ]) {
          canvas.drawRRect(
            RRect.fromRectAndRadius(rect, const Radius.circular(1.5)),
            paint,
          );
        }
      case LinearIconKind.tasks:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(8, 2, 8, 4),
            const Radius.circular(1),
          ),
          paint,
        );
        final Path clip = Path()
          ..moveTo(16, 4)
          ..lineTo(18, 4)
          ..quadraticBezierTo(20, 4, 20, 6)
          ..lineTo(20, 20)
          ..quadraticBezierTo(20, 22, 18, 22)
          ..lineTo(6, 22)
          ..quadraticBezierTo(4, 22, 4, 20)
          ..lineTo(4, 6)
          ..quadraticBezierTo(4, 4, 6, 4)
          ..lineTo(8, 4);
        canvas.drawPath(clip, paint);
        final Path tick = Path()
          ..moveTo(9, 14)
          ..lineTo(11, 16)
          ..lineTo(15, 12);
        canvas.drawPath(tick, paint);
      case LinearIconKind.pin:
        canvas.drawLine(const Offset(12, 17), const Offset(12, 22), paint);
        final Path body = Path()
          ..moveTo(8, 4)
          ..lineTo(16, 4)
          ..lineTo(15, 10)
          ..lineTo(18, 14)
          ..lineTo(18, 17)
          ..lineTo(6, 17)
          ..lineTo(6, 14)
          ..lineTo(9, 10)
          ..close();
        canvas.drawPath(body, paint);
      case LinearIconKind.split:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(4, 3, 16, 18),
            const Radius.circular(2),
          ),
          paint,
        );
        canvas.drawLine(const Offset(8, 8), const Offset(16, 8), paint);
        canvas.drawLine(const Offset(8, 12), const Offset(16, 12), paint);
        canvas.drawLine(const Offset(8, 16), const Offset(13, 16), paint);
      case LinearIconKind.vote:
        final Path axes = Path()
          ..moveTo(3, 3)
          ..lineTo(3, 21)
          ..lineTo(21, 21);
        canvas.drawPath(axes, paint);
        canvas.drawRect(const Rect.fromLTWH(7, 11, 3, 6), paint);
        canvas.drawRect(const Rect.fromLTWH(12, 7, 3, 10), paint);
        canvas.drawRect(const Rect.fromLTWH(17, 13, 3, 4), paint);
      case LinearIconKind.image:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(3, 3, 18, 18),
            const Radius.circular(2),
          ),
          paint,
        );
        canvas.drawCircle(const Offset(8.5, 8.5), 1.5, paint);
        final Path hills = Path()
          ..moveTo(21, 15)
          ..lineTo(16, 10)
          ..lineTo(6, 21);
        canvas.drawPath(hills, paint);
      case LinearIconKind.file:
        final Path p = Path()
          ..moveTo(15, 2)
          ..lineTo(6, 2)
          ..quadraticBezierTo(4, 2, 4, 4)
          ..lineTo(4, 20)
          ..quadraticBezierTo(4, 22, 6, 22)
          ..lineTo(18, 22)
          ..quadraticBezierTo(20, 22, 20, 20)
          ..lineTo(20, 7)
          ..close();
        canvas.drawPath(p, paint);
        final Path corner = Path()
          ..moveTo(14, 2)
          ..lineTo(14, 7)
          ..lineTo(20, 7);
        canvas.drawPath(corner, paint);
      case LinearIconKind.video:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(2, 6, 14, 12),
            const Radius.circular(2.5),
          ),
          paint,
        );
        final Path lens = Path()
          ..moveTo(16, 10)
          ..lineTo(22, 7)
          ..lineTo(22, 17)
          ..lineTo(16, 14)
          ..close();
        canvas.drawPath(lens, paint);
      case LinearIconKind.smile:
        canvas.drawCircle(const Offset(12, 12), 9, paint);
        canvas.drawCircle(const Offset(9, 10), 0.8, paint);
        canvas.drawCircle(const Offset(15, 10), 0.8, paint);
        final Path arc = Path()
          ..moveTo(8.5, 14.2)
          ..quadraticBezierTo(12, 17.5, 15.5, 14.2);
        canvas.drawPath(arc, paint);
      case LinearIconKind.map:
        final Path fold = Path()
          ..moveTo(3, 6)
          ..lineTo(9, 3)
          ..lineTo(15, 6)
          ..lineTo(21, 3)
          ..lineTo(21, 18)
          ..lineTo(15, 21)
          ..lineTo(9, 18)
          ..lineTo(3, 21)
          ..close();
        canvas.drawPath(fold, paint);
        canvas.drawLine(const Offset(9, 3), const Offset(9, 18), paint);
        canvas.drawLine(const Offset(15, 6), const Offset(15, 21), paint);
      case LinearIconKind.close:
        canvas.drawLine(const Offset(18, 6), const Offset(6, 18), paint);
        canvas.drawLine(const Offset(6, 6), const Offset(18, 18), paint);
      case LinearIconKind.check:
        final Path p = Path()
          ..moveTo(20, 6)
          ..lineTo(9, 17)
          ..lineTo(4, 12);
        canvas.drawPath(p, paint);
      case LinearIconKind.copy:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(9, 9, 11, 11),
            const Radius.circular(2),
          ),
          paint,
        );
        final Path backRect = Path()
          ..moveTo(5, 15)
          ..lineTo(4, 15)
          ..quadraticBezierTo(3, 15, 3, 14)
          ..lineTo(3, 4)
          ..quadraticBezierTo(3, 3, 4, 3)
          ..lineTo(14, 3)
          ..quadraticBezierTo(15, 3, 15, 4)
          ..lineTo(15, 5);
        canvas.drawPath(backRect, paint);
      case LinearIconKind.eye:
        final Path eye = Path()
          ..moveTo(2, 12)
          ..quadraticBezierTo(12, 4, 22, 12)
          ..quadraticBezierTo(12, 20, 2, 12)
          ..close();
        canvas.drawPath(eye, paint);
        canvas.drawCircle(const Offset(12, 12), 2.5, paint);
      case LinearIconKind.eyeOff:
        final Path eye = Path()
          ..moveTo(2, 12)
          ..quadraticBezierTo(12, 4, 22, 12)
          ..quadraticBezierTo(12, 20, 2, 12)
          ..close();
        canvas.drawPath(eye, paint);
        canvas.drawLine(const Offset(4, 4), const Offset(20, 20), paint);
      case LinearIconKind.mic:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(9, 2, 6, 11),
            const Radius.circular(3),
          ),
          paint,
        );
        final Path cradle = Path()
          ..moveTo(5, 10)
          ..lineTo(5, 11)
          ..arcToPoint(
            const Offset(19, 11),
            radius: const Radius.circular(7),
            clockwise: false,
          )
          ..lineTo(19, 10);
        canvas.drawPath(cradle, paint);
        canvas.drawLine(const Offset(12, 18), const Offset(12, 22), paint);
        canvas.drawLine(const Offset(8, 22), const Offset(16, 22), paint);
      case LinearIconKind.download:
        canvas.drawLine(const Offset(12, 3), const Offset(12, 15), paint);
        final Path arrow = Path()
          ..moveTo(7, 10)
          ..lineTo(12, 15)
          ..lineTo(17, 10);
        canvas.drawPath(arrow, paint);
        final Path tray = Path()
          ..moveTo(4, 16)
          ..lineTo(4, 19)
          ..quadraticBezierTo(4, 20.5, 5.5, 20.5)
          ..lineTo(18.5, 20.5)
          ..quadraticBezierTo(20, 20.5, 20, 19)
          ..lineTo(20, 16);
        canvas.drawPath(tray, paint);
      case LinearIconKind.play:
        final Path p = Path()
          ..moveTo(7, 4)
          ..lineTo(19, 12)
          ..lineTo(7, 20)
          ..close();
        canvas.drawPath(p, paint);
      case LinearIconKind.stopSquare:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(6, 6, 12, 12),
            const Radius.circular(2.5),
          ),
          paint,
        );
      case LinearIconKind.zoomIn:
        canvas.drawCircle(const Offset(10.5, 10.5), 6.5, paint);
        canvas.drawLine(const Offset(20, 20), const Offset(15.2, 15.2), paint);
        canvas.drawLine(const Offset(10.5, 7.5), const Offset(10.5, 13.5), paint);
        canvas.drawLine(const Offset(7.5, 10.5), const Offset(13.5, 10.5), paint);
      case LinearIconKind.edit:
        final Path box = Path()
          ..moveTo(11, 4)
          ..lineTo(4, 4)
          ..quadraticBezierTo(3, 4, 3, 5)
          ..lineTo(3, 20)
          ..quadraticBezierTo(3, 21, 4, 21)
          ..lineTo(19, 21)
          ..quadraticBezierTo(20, 21, 20, 20)
          ..lineTo(20, 13);
        canvas.drawPath(box, paint);
        final Path pen = Path()
          ..moveTo(18.5, 2.5)
          ..quadraticBezierTo(20, 1, 21.5, 2.5)
          ..quadraticBezierTo(23, 4, 21.5, 5.5)
          ..lineTo(12, 15)
          ..lineTo(8, 16)
          ..lineTo(9, 12)
          ..close();
        canvas.drawPath(pen, paint);
      case LinearIconKind.undo:
        final Path arrow = Path()
          ..moveTo(9, 14)
          ..lineTo(4, 9)
          ..lineTo(9, 4);
        canvas.drawPath(arrow, paint);
        final Path arc = Path()
          ..moveTo(4, 9)
          ..lineTo(14.5, 9)
          ..arcToPoint(
            const Offset(14.5, 20),
            radius: const Radius.circular(5.5),
            clockwise: true,
          )
          ..lineTo(11, 20);
        canvas.drawPath(arc, paint);
      case LinearIconKind.forward:
        final Path arrow = Path()
          ..moveTo(15, 14)
          ..lineTo(20, 9)
          ..lineTo(15, 4);
        canvas.drawPath(arrow, paint);
        final Path stem = Path()
          ..moveTo(4, 20)
          ..lineTo(4, 13)
          ..quadraticBezierTo(4, 9, 8, 9)
          ..lineTo(20, 9);
        canvas.drawPath(stem, paint);
      case LinearIconKind.checkSquare:
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            const Rect.fromLTWH(3, 3, 18, 18),
            const Radius.circular(4),
          ),
          paint,
        );
        final Path tick = Path()
          ..moveTo(8, 12)
          ..lineTo(11, 15)
          ..lineTo(16, 9);
        canvas.drawPath(tick, paint);
      case LinearIconKind.arrowDown:
        canvas.drawLine(const Offset(12, 5), const Offset(12, 19), paint);
        final Path tip = Path()
          ..moveTo(6, 13)
          ..lineTo(12, 19)
          ..lineTo(18, 13);
        canvas.drawPath(tip, paint);
      case LinearIconKind.bell:
        final Path bell = Path()
          ..moveTo(18, 8)
          ..arcToPoint(
            const Offset(6, 8),
            radius: const Radius.circular(6),
            clockwise: false,
          )
          ..quadraticBezierTo(6, 15, 3, 17)
          ..lineTo(21, 17)
          ..quadraticBezierTo(18, 15, 18, 8);
        canvas.drawPath(bell, paint);
        canvas.drawArc(
          const Rect.fromLTWH(9.5, 18, 5, 3),
          0,
          3.14159,
          false,
          paint,
        );
      case LinearIconKind.bellOff:
        final Path bellOff = Path()
          ..moveTo(18, 8)
          ..arcToPoint(
            const Offset(6, 8),
            radius: const Radius.circular(6),
            clockwise: false,
          )
          ..quadraticBezierTo(6, 15, 3, 17)
          ..lineTo(21, 17);
        canvas.drawPath(bellOff, paint);
        canvas.drawLine(const Offset(4, 4), const Offset(20, 20), paint);
      case LinearIconKind.ban:
        canvas.drawCircle(const Offset(12, 12), 9, paint);
        canvas.drawLine(const Offset(5.6, 5.6), const Offset(18.4, 18.4), paint);
      case LinearIconKind.userPlus:
        canvas.drawCircle(const Offset(9, 7), 4, paint);
        final Path body = Path()
          ..moveTo(2, 21)
          ..quadraticBezierTo(2, 15, 9, 15)
          ..quadraticBezierTo(16, 15, 16, 21);
        canvas.drawPath(body, paint);
        canvas.drawLine(const Offset(19, 8), const Offset(19, 14), paint);
        canvas.drawLine(const Offset(16, 11), const Offset(22, 11), paint);
      case LinearIconKind.logOut:
        final Path door = Path()
          ..moveTo(9, 21)
          ..lineTo(5, 21)
          ..quadraticBezierTo(3, 21, 3, 19)
          ..lineTo(3, 5)
          ..quadraticBezierTo(3, 3, 5, 3)
          ..lineTo(9, 3);
        canvas.drawPath(door, paint);
        canvas.drawLine(const Offset(9, 12), const Offset(21, 12), paint);
        final Path arrowOut = Path()
          ..moveTo(16, 7)
          ..lineTo(21, 12)
          ..lineTo(16, 17);
        canvas.drawPath(arrowOut, paint);
      case LinearIconKind.megaphone:
        final Path horn = Path()
          ..moveTo(3, 11)
          ..lineTo(18, 5)
          ..lineTo(18, 19)
          ..lineTo(3, 13)
          ..close();
        canvas.drawPath(horn, paint);
        canvas.drawLine(const Offset(7, 14), const Offset(9, 20), paint);
      case LinearIconKind.code:
        final Path left = Path()
          ..moveTo(8, 7)
          ..lineTo(3, 12)
          ..lineTo(8, 17);
        final Path right = Path()
          ..moveTo(16, 7)
          ..lineTo(21, 12)
          ..lineTo(16, 17);
        canvas.drawPath(left, paint);
        canvas.drawPath(right, paint);
        canvas.drawLine(const Offset(14, 5), const Offset(10, 19), paint);
      case LinearIconKind.maximize:
        final Path corners = Path()
          ..moveTo(4, 9)
          ..lineTo(4, 4)
          ..lineTo(9, 4)
          ..moveTo(15, 4)
          ..lineTo(20, 4)
          ..lineTo(20, 9)
          ..moveTo(20, 15)
          ..lineTo(20, 20)
          ..lineTo(15, 20)
          ..moveTo(9, 20)
          ..lineTo(4, 20)
          ..lineTo(4, 15);
        canvas.drawPath(corners, paint);
      case LinearIconKind.minimize:
        final Path inward = Path()
          ..moveTo(4, 10)
          ..lineTo(9, 10)
          ..lineTo(9, 5)
          ..moveTo(15, 5)
          ..lineTo(15, 10)
          ..lineTo(20, 10)
          ..moveTo(20, 14)
          ..lineTo(15, 14)
          ..lineTo(15, 19)
          ..moveTo(9, 19)
          ..lineTo(9, 14)
          ..lineTo(4, 14);
        canvas.drawPath(inward, paint);
    }

    canvas.restore();
  }

  @override
  bool shouldRepaint(covariant _LinearIconPainter oldDelegate) {
    return oldDelegate.kind != kind ||
        oldDelegate.color != color ||
        oldDelegate.strokeWidth != strokeWidth;
  }
}
