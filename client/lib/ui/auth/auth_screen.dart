import 'dart:async';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';

enum _AuthMode { login, register }

/// Consumer-clean Modern Pure Light authentication screen (`登录` / `注册`).
class AuthScreen extends StatefulWidget {
  const AuthScreen({super.key, required this.store});

  final AppStore store;

  @override
  State<AuthScreen> createState() => _AuthScreenState();
}

class _AuthScreenState extends State<AuthScreen> {
  _AuthMode _mode = _AuthMode.login;
  bool _obscurePassword = true;
  bool _showInviteCode = false;
  String? _localError;

  final TextEditingController _serverUrlCtrl = TextEditingController();
  final TextEditingController _usernameCtrl = TextEditingController();
  final TextEditingController _displayNameCtrl = TextEditingController();
  final TextEditingController _passwordCtrl = TextEditingController();
  final TextEditingController _inviteCodeCtrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    _serverUrlCtrl.text =
        widget.store.apiClient.baseUrl.replaceAll(RegExp(r'/+$'), '');
  }

  @override
  void dispose() {
    _serverUrlCtrl.dispose();
    _usernameCtrl.dispose();
    _displayNameCtrl.dispose();
    _passwordCtrl.dispose();
    _inviteCodeCtrl.dispose();
    super.dispose();
  }

  void _switchMode(_AuthMode next) {
    if (_mode == next) return;
    setState(() {
      _mode = next;
      _localError = null;
    });
    widget.store.clearAuthError();
  }

  bool _applyServerUrl() {
    if (kIsWeb) return true;
    final err = widget.store.updateServerUrl(_serverUrlCtrl.text);
    if (err != null) {
      setState(() => _localError = err);
      return false;
    }
    return true;
  }

  Future<void> _submit() async {
    final store = widget.store;
    if (store.authBusy) return;
    if (!_applyServerUrl()) return;

    final username = _usernameCtrl.text.trim();
    final passcode = _passwordCtrl.text;
    final displayName = _displayNameCtrl.text.trim();
    final inviteCode = _inviteCodeCtrl.text.trim();

    if (username.isEmpty) {
      setState(() => _localError = '请输入用户名');
      return;
    }
    if (passcode.isEmpty) {
      setState(() => _localError = '请输入密码');
      return;
    }
    if (_mode == _AuthMode.register && passcode.length < 6) {
      setState(() => _localError = '密码长度至少为 6 位');
      return;
    }

    setState(() => _localError = null);
    if (_mode == _AuthMode.login) {
      await store.loginAccount(username: username, passcode: passcode);
    } else {
      await store.registerAccount(
        username: username,
        passcode: passcode,
        displayName: displayName.isEmpty ? null : displayName,
        inviteCode: inviteCode.isEmpty ? null : inviteCode,
      );
    }
  }

  InputDecoration _fieldDecoration({
    required String hint,
    Widget? suffixIcon,
  }) {
    return InputDecoration(
      hintText: hint,
      hintStyle: const TextStyle(
        fontSize: 13.5,
        color: AppColors.textMuted,
      ),
      filled: true,
      fillColor: AppColors.surfaceSubtle,
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      suffixIcon: suffixIcon,
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: const BorderSide(color: AppColors.borderHairline),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: const BorderSide(color: AppColors.bubbleSelf, width: 1.5),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.store,
      builder: (context, _) {
        final store = widget.store;
        final errorText = _localError ?? store.authError;
        final isRegister = _mode == _AuthMode.register;
        final pendingInvite = store.pendingRoomInviteCode ?? '';

        return Scaffold(
          backgroundColor: AppColors.bgChatCanvas,
          body: SafeArea(
            child: Center(
              child: SingleChildScrollView(
                padding: const EdgeInsets.all(20),
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 400),
                  child: Container(
                    padding: const EdgeInsets.fromLTRB(26, 28, 26, 26),
                    decoration: BoxDecoration(
                      color: AppColors.bgApp,
                      borderRadius: BorderRadius.circular(AppRadii.panel),
                      border: Border.all(color: AppColors.borderHairline),
                      boxShadow: const [
                        BoxShadow(
                          color: Color(0x0D0F172A),
                          blurRadius: 24,
                          offset: Offset(0, 8),
                        ),
                      ],
                    ),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Row(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            Container(
                              width: 40,
                              height: 40,
                              decoration: BoxDecoration(
                                borderRadius: BorderRadius.circular(12),
                                gradient: const LinearGradient(
                                  begin: Alignment.topLeft,
                                  end: Alignment.bottomRight,
                                  colors: [
                                    AppColors.bubbleSelf,
                                    AppColors.agentAccent,
                                  ],
                                ),
                              ),
                              alignment: Alignment.center,
                              child: const LinearIcon(
                                LinearIconKind.chat,
                                size: 20,
                                color: Colors.white,
                              ),
                            ),
                            const SizedBox(width: 12),
                            const Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  'AgenticIM',
                                  style: TextStyle(
                                    fontSize: 19,
                                    fontWeight: FontWeight.w800,
                                    color: AppColors.textPrimary,
                                    letterSpacing: -0.3,
                                  ),
                                ),
                                Text(
                                  '纯净即时通讯',
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ],
                            ),
                          ],
                        ),
                        const SizedBox(height: 22),

                        // Segmented toggle: 登录 / 注册
                        Container(
                          padding: const EdgeInsets.all(3),
                          decoration: BoxDecoration(
                            color: AppColors.surfaceInput,
                            borderRadius: BorderRadius.circular(11),
                          ),
                          child: Row(
                            children: [
                              Expanded(
                                child: _ModeSegment(
                                  label: '登录',
                                  active: !isRegister,
                                  onTap: () => _switchMode(_AuthMode.login),
                                ),
                              ),
                              Expanded(
                                child: _ModeSegment(
                                  label: '注册',
                                  active: isRegister,
                                  onTap: () => _switchMode(_AuthMode.register),
                                ),
                              ),
                            ],
                          ),
                        ),
                        if (pendingInvite.isNotEmpty) ...[
                          const SizedBox(height: 14),
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 12,
                              vertical: 9,
                            ),
                            decoration: BoxDecoration(
                              color: AppColors.pillActiveBg,
                              borderRadius: BorderRadius.circular(10),
                              border: Border.all(
                                color: AppColors.pillActiveBorder,
                              ),
                            ),
                            child: Text(
                              '受邀加入群聊（邀请码：$pendingInvite）· 登录后或一键注册自动进群',
                              style: const TextStyle(
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                                color: AppColors.bubbleSelf,
                                height: 1.4,
                              ),
                            ),
                          ),
                        ],
                        const SizedBox(height: 18),

                        if (errorText != null && errorText.isNotEmpty) ...[
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 12,
                              vertical: 10,
                            ),
                            decoration: BoxDecoration(
                              color: AppColors.dangerTint,
                              borderRadius: BorderRadius.circular(10),
                              border: Border.all(color: AppColors.dangerBorder),
                            ),
                            child: Text(
                              errorText,
                              style: const TextStyle(
                                fontSize: 12.5,
                                fontWeight: FontWeight.w500,
                                color: AppColors.dangerAccent,
                                height: 1.4,
                              ),
                            ),
                          ),
                          const SizedBox(height: 14),
                        ],

                        const _FieldLabel('用户名'),
                        const SizedBox(height: 6),
                        TextField(
                          controller: _usernameCtrl,
                          enabled: !store.authBusy,
                          textInputAction: TextInputAction.next,
                          onChanged: (_) {
                            if (_localError != null) {
                              setState(() => _localError = null);
                            }
                            store.clearAuthError();
                          },
                          style: const TextStyle(
                            fontSize: 14,
                            color: AppColors.textPrimary,
                          ),
                          decoration: _fieldDecoration(hint: '输入用户名'),
                        ),

                        if (isRegister) ...[
                          const SizedBox(height: 14),
                          const _FieldLabel('显示昵称（可选）'),
                          const SizedBox(height: 6),
                          TextField(
                            controller: _displayNameCtrl,
                            enabled: !store.authBusy,
                            textInputAction: TextInputAction.next,
                            style: const TextStyle(
                              fontSize: 14,
                              color: AppColors.textPrimary,
                            ),
                            decoration: _fieldDecoration(
                              hint: '聊天中展示的名称，默认同用户名',
                            ),
                          ),
                        ],

                        const SizedBox(height: 14),
                        const _FieldLabel('密码'),
                        const SizedBox(height: 6),
                        TextField(
                          controller: _passwordCtrl,
                          enabled: !store.authBusy,
                          obscureText: _obscurePassword,
                          textInputAction: isRegister && _showInviteCode
                              ? TextInputAction.next
                              : TextInputAction.done,
                          onSubmitted: (_) {
                            if (!isRegister || !_showInviteCode) {
                              _submit();
                            }
                          },
                          onChanged: (_) {
                            if (_localError != null) {
                              setState(() => _localError = null);
                            }
                            store.clearAuthError();
                          },
                          style: const TextStyle(
                            fontSize: 14,
                            color: AppColors.textPrimary,
                          ),
                          decoration: _fieldDecoration(
                            hint: isRegister ? '设置密码（至少 6 位）' : '输入密码',
                            suffixIcon: InkWell(
                              borderRadius: BorderRadius.circular(8),
                              onTap: () => setState(
                                () => _obscurePassword = !_obscurePassword,
                              ),
                              child: Padding(
                                padding: const EdgeInsets.all(10),
                                child: LinearIcon(
                                  _obscurePassword
                                      ? LinearIconKind.eye
                                      : LinearIconKind.eyeOff,
                                  size: 18,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                            ),
                          ),
                        ),

                        if (isRegister) ...[
                          const SizedBox(height: 10),
                          if (!_showInviteCode)
                            Align(
                              alignment: Alignment.centerLeft,
                              child: InkWell(
                                borderRadius: BorderRadius.circular(6),
                                onTap: () =>
                                    setState(() => _showInviteCode = true),
                                child: const Padding(
                                  padding: EdgeInsets.symmetric(
                                    vertical: 4,
                                    horizontal: 2,
                                  ),
                                  child: Text(
                                    '+ 填写邀请码（可选）',
                                    style: TextStyle(
                                      fontSize: 12.5,
                                      fontWeight: FontWeight.w500,
                                      color: AppColors.textSecondary,
                                    ),
                                  ),
                                ),
                              ),
                            )
                          else ...[
                            const SizedBox(height: 4),
                            const _FieldLabel('邀请码（可选）'),
                            const SizedBox(height: 6),
                            TextField(
                              controller: _inviteCodeCtrl,
                              enabled: !store.authBusy,
                              textInputAction: TextInputAction.done,
                              onSubmitted: (_) => _submit(),
                              style: const TextStyle(
                                fontSize: 14,
                                color: AppColors.textPrimary,
                              ),
                              decoration: _fieldDecoration(
                                hint: '如服务器开启注册邀请码请填写',
                              ),
                            ),
                          ],
                        ],

                        if (!kIsWeb) ...[
                          const SizedBox(height: 14),
                          const _FieldLabel('服务器地址'),
                          const SizedBox(height: 6),
                          TextField(
                            controller: _serverUrlCtrl,
                            enabled: !store.authBusy,
                            keyboardType: TextInputType.url,
                            autocorrect: false,
                            textInputAction: TextInputAction.done,
                            onSubmitted: (_) => _submit(),
                            onChanged: (_) {
                              if (_localError != null) {
                                setState(() => _localError = null);
                              }
                              store.clearAuthError();
                            },
                            style: const TextStyle(
                              fontSize: 14,
                              color: AppColors.textPrimary,
                            ),
                            decoration: _fieldDecoration(
                              hint: '例如 http://192.168.1.10:8090',
                            ),
                          ),
                        ],

                        const SizedBox(height: 20),
                        SizedBox(
                          height: 44,
                          child: ElevatedButton(
                            onPressed: store.authBusy ? null : _submit,
                            style: ElevatedButton.styleFrom(
                              backgroundColor: AppColors.bubbleSelf,
                              foregroundColor: Colors.white,
                              disabledBackgroundColor:
                                  AppColors.bubbleSelf.withValues(alpha: 0.6),
                              elevation: 0,
                              shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(10),
                              ),
                            ),
                            child: store.authBusy
                                ? const SizedBox(
                                    width: 18,
                                    height: 18,
                                    child: CircularProgressIndicator(
                                      strokeWidth: 2,
                                      color: Colors.white,
                                    ),
                                  )
                                  : Text(
                                      isRegister ? '创建账号并登录' : '登录',
                                      style: const TextStyle(
                                        fontSize: 14.5,
                                        fontWeight: FontWeight.w700,
                                      ),
                                    ),
                            ),
                          ),
                        const SizedBox(height: 14),
                        const Row(
                          children: [
                            Expanded(
                              child: Divider(
                                height: 1,
                                color: AppColors.borderHairline,
                              ),
                            ),
                            Padding(
                              padding: EdgeInsets.symmetric(horizontal: 10),
                              child: Text(
                                '或',
                                style: TextStyle(
                                  fontSize: 12,
                                  color: AppColors.textMuted,
                                ),
                              ),
                            ),
                            Expanded(
                              child: Divider(
                                height: 1,
                                color: AppColors.borderHairline,
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 12),
                        SizedBox(
                          height: 42,
                          child: OutlinedButton(
                            onPressed: store.authBusy
                                ? null
                                : () {
                                    if (!_applyServerUrl()) return;
                                    setState(() => _localError = null);
                                    unawaited(
                                      store.quickRegisterBrowserAccount(
                                        inviteCode: _inviteCodeCtrl.text.trim(),
                                      ),
                                    );
                                  },
                            style: OutlinedButton.styleFrom(
                              backgroundColor: AppColors.surfaceSubtle,
                              foregroundColor: AppColors.textPrimary,
                              side: const BorderSide(
                                color: AppColors.borderHairline,
                              ),
                              shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(10),
                              ),
                            ),
                            child: const Text(
                              '一键注册并绑定当前浏览器',
                              style: TextStyle(
                                fontSize: 13.5,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(height: 6),
                        const Text(
                          '自动生成用户名与密码，并在当前浏览器保持登录状态',
                          textAlign: TextAlign.center,
                          style: TextStyle(
                            fontSize: 11.5,
                            color: AppColors.textMuted,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}

class _ModeSegment extends StatelessWidget {
  const _ModeSegment({
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(8),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 140),
        padding: const EdgeInsets.symmetric(vertical: 8),
        decoration: BoxDecoration(
          color: active ? AppColors.bgApp : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
          boxShadow: active
              ? const [
                  BoxShadow(
                    color: Color(0x0F0F172A),
                    blurRadius: 4,
                    offset: Offset(0, 1),
                  ),
                ]
              : null,
        ),
        alignment: Alignment.center,
        child: Text(
          label,
          style: TextStyle(
            fontSize: 13.5,
            fontWeight: active ? FontWeight.w700 : FontWeight.w500,
            color: active ? AppColors.textPrimary : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _FieldLabel extends StatelessWidget {
  const _FieldLabel(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    return Text(
      text,
      style: const TextStyle(
        fontSize: 12.5,
        fontWeight: FontWeight.w600,
        color: AppColors.textPrimary,
      ),
    );
  }
}
