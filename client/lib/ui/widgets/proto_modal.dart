import 'package:flutter/material.dart';

import '../../theme/app_theme.dart';

/// 统一对标 `prototypes/open-im-prototype.html` 中 `.modal-overlay` / `.modal-box` 的轻盈弹窗容器。
class ProtoDialogShell extends StatelessWidget {
  const ProtoDialogShell({
    super.key,
    required this.child,
    this.maxWidth = 400,
    this.padding = const EdgeInsets.all(18),
  });

  final Widget child;
  final double maxWidth;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final screenH = MediaQuery.sizeOf(context).height;
    return Dialog(
      backgroundColor: AppColors.bgApp,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: const BorderSide(color: AppColors.borderHairline, width: 1),
      ),
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxWidth: maxWidth,
          maxHeight: (screenH - 40).clamp(240.0, 760.0),
        ),
        child: Container(
          decoration: BoxDecoration(
            color: AppColors.bgApp,
            borderRadius: BorderRadius.circular(16),
            boxShadow: const [
              BoxShadow(
                color: Color(0x1F0F172A),
                blurRadius: 28,
                offset: Offset(0, 12),
              ),
            ],
          ),
          child: SingleChildScrollView(
            padding: padding,
            child: child,
          ),
        ),
      ),
    );
  }
}

/// 弹窗顶部标题栏：支持纯标题或自定义 Tab 区域 + 右侧圆角关闭按钮。
class ProtoModalHeader extends StatelessWidget {
  const ProtoModalHeader({
    super.key,
    this.title,
    this.leading,
    this.subtitle,
    this.onClose,
  }) : assert(title != null || leading != null);

  final String? title;
  final Widget? leading;
  final String? subtitle;
  final VoidCallback? onClose;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Expanded(
              child:
                  leading ??
                  Text(
                    title ?? '',
                    style: const TextStyle(
                      fontSize: 15,
                      fontWeight: FontWeight.w700,
                      color: AppColors.textPrimary,
                      height: 1.35,
                    ),
                  ),
            ),
            const SizedBox(width: 8),
            Tooltip(
              message: '关闭',
              child: InkWell(
                onTap: onClose ?? () => Navigator.of(context).pop(),
                borderRadius: BorderRadius.circular(8),
                child: Container(
                  width: 28,
                  height: 28,
                  decoration: BoxDecoration(
                    color: const Color(0xFFF3F4F6),
                    borderRadius: BorderRadius.circular(8),
                  ),
                  alignment: Alignment.center,
                  child: const Icon(
                    Icons.close_rounded,
                    size: 16,
                    color: Color(0xFF6B7280),
                  ),
                ),
              ),
            ),
          ],
        ),
        if (subtitle != null && subtitle!.isNotEmpty) ...[
          const SizedBox(height: 6),
          Text(
            subtitle!,
            style: const TextStyle(
              fontSize: 12,
              color: Color(0xFF6B7280),
              height: 1.5,
            ),
          ),
        ],
      ],
    );
  }
}

/// 原型风格表单项：顶部标签 + 1px `#D1D5DB` 圆角白底输入框，拒绝 Material 截断边框标签。
class ProtoFormField extends StatelessWidget {
  const ProtoFormField({
    super.key,
    required this.label,
    required this.controller,
    this.hintText,
    this.helperText,
    this.errorText,
    this.maxLines = 1,
    this.minLines,
    this.maxLength,
    this.obscureText = false,
    this.autofocus = false,
    this.readOnly = false,
    this.keyboardType,
    this.textInputAction,
    this.suffixIcon,
    this.onChanged,
    this.onSubmitted,
  });

  final String label;
  final TextEditingController controller;
  final String? hintText;
  final String? helperText;
  final String? errorText;
  final int maxLines;
  final int? minLines;
  final int? maxLength;
  final bool obscureText;
  final bool autofocus;
  final bool readOnly;
  final TextInputType? keyboardType;
  final TextInputAction? textInputAction;
  final Widget? suffixIcon;
  final ValueChanged<String>? onChanged;
  final ValueChanged<String>? onSubmitted;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          label,
          style: const TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: Color(0xFF374151),
          ),
        ),
        const SizedBox(height: 6),
        TextField(
          controller: controller,
          maxLines: maxLines,
          minLines: minLines,
          maxLength: maxLength,
          obscureText: obscureText,
          autofocus: autofocus,
          readOnly: readOnly,
          keyboardType: keyboardType,
          textInputAction: textInputAction,
          onChanged: onChanged,
          onSubmitted: onSubmitted,
          style: const TextStyle(fontSize: 13, color: AppColors.textPrimary),
          decoration: InputDecoration(
            hintText: hintText,
            helperText: helperText,
            errorText: errorText,
            suffixIcon: suffixIcon,
            counterText: maxLength != null ? '' : null,
          ),
        ),
      ],
    );
  }
}

/// 弹窗底部操作区：次要取消按钮（`.btn-secondary`）+ 主操作按钮（`.btn-primary`）。
class ProtoModalFooter extends StatelessWidget {
  const ProtoModalFooter({
    super.key,
    this.cancelLabel = '取消',
    this.onCancel,
    required this.confirmLabel,
    this.onConfirm,
    this.isDanger = false,
    this.isBusy = false,
  });

  final String cancelLabel;
  final VoidCallback? onCancel;
  final String confirmLabel;
  final VoidCallback? onConfirm;
  final bool isDanger;
  final bool isBusy;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisAlignment: MainAxisAlignment.end,
      children: [
        OutlinedButton(
          onPressed: isBusy ? null : (onCancel ?? () => Navigator.of(context).pop()),
          child: Text(cancelLabel),
        ),
        const SizedBox(width: 8),
        ElevatedButton(
          onPressed: isBusy ? null : onConfirm,
          style: isDanger
              ? ElevatedButton.styleFrom(
                  backgroundColor: AppColors.dangerAccent,
                  foregroundColor: Colors.white,
                )
              : null,
          child: isBusy
              ? const SizedBox(
                  width: 14,
                  height: 14,
                  child: CircularProgressIndicator(
                    strokeWidth: 1.8,
                    color: Colors.white,
                  ),
                )
              : Text(confirmLabel),
        ),
      ],
    );
  }
}

/// 原型风格柔和分隔线，替代 Material 默认深黑 Divider。
class ProtoDivider extends StatelessWidget {
  const ProtoDivider({super.key, this.verticalMargin = 14});

  final double verticalMargin;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: EdgeInsets.symmetric(vertical: verticalMargin),
      height: 1,
      color: AppColors.borderHairline,
    );
  }
}
