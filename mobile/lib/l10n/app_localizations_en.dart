// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for English (`en`).
class AppLocalizationsEn extends AppLocalizations {
  AppLocalizationsEn([String locale = 'en']) : super(locale);

  @override
  String get appTitle => 'Action ReDeck';

  @override
  String get navGame => 'Game';

  @override
  String get navScan => 'Scan';

  @override
  String get navResults => 'Results';

  @override
  String get navWatch => 'Watchlist';

  @override
  String get settings => 'Settings';

  @override
  String get cancel => 'Cancel';

  @override
  String get ok => 'OK';

  @override
  String get retry => 'Retry';

  @override
  String get close => 'Close';

  @override
  String get save => 'Save';

  @override
  String get refresh => 'Refresh';

  @override
  String get connOnline => 'Connected';

  @override
  String get connConnecting => 'Connecting…';

  @override
  String get connOffline => 'Offline, retrying…';

  @override
  String get connUnauthorized => 'Token rejected: pair the Deck again';

  @override
  String get connIdle => 'Not connected';

  @override
  String get insecureBanner =>
      'Unencrypted connection (--insecure-http debug mode)';

  @override
  String get pairTitle => 'Pair a Steam Deck';

  @override
  String get pairIntro =>
      'On the Deck, run “redeck serve”, then scan the QR code it shows, or paste the redeck://pair… URL printed below it.';

  @override
  String get pairScan => 'Scan the QR code';

  @override
  String get pairPasteLabel => 'Pairing URL';

  @override
  String get pairPaste => 'Paste';

  @override
  String get pairButton => 'Pair';

  @override
  String get pairChecking => 'Checking the connection…';

  @override
  String get pairInsecureTitle => 'Unencrypted connection';

  @override
  String get pairInsecureBody =>
      'This Deck was started with --insecure-http: the token and all data will travel in clear text over Wi-Fi. Use only for debugging on a trusted network.';

  @override
  String get pairInsecureAccept => 'Continue unencrypted';

  @override
  String get pairErrNotRedeck => 'This is not a redeck://pair URL.';

  @override
  String get pairErrVersion => 'Unsupported pairing version: update the app.';

  @override
  String get pairErrHost => 'Invalid Deck IP address.';

  @override
  String get pairErrPort => 'Invalid port.';

  @override
  String get pairErrToken => 'Invalid token.';

  @override
  String get pairErrFingerprint => 'Invalid certificate fingerprint.';

  @override
  String get pairErrMissingFp => 'Certificate fingerprint missing.';

  @override
  String get pairErrScheme => 'Inconsistent security parameters.';

  @override
  String get scannerTitle => 'Scan the Deck\'s QR';

  @override
  String get scannerHint => 'Point at the QR code shown by “redeck serve”.';

  @override
  String get scannerNotRedeck => 'QR code not recognized';

  @override
  String get errNetwork =>
      'Deck unreachable. Check Wi-Fi and that “redeck serve” is running.';

  @override
  String get errTimeout => 'The Deck is not responding (timeout).';

  @override
  String get errPinMismatch =>
      'The Deck\'s certificate does not match the paired fingerprint. Pair again if the Deck was reinstalled; otherwise someone may be intercepting.';

  @override
  String get errTls => 'Secure connection failed.';

  @override
  String get errBadResponse => 'Unexpected response from the Deck.';

  @override
  String get errUnauthorized => 'Token rejected: pair the Deck again.';

  @override
  String errGeneric(String code) {
    return 'Error ($code)';
  }

  @override
  String get gameNone => 'No game detected';

  @override
  String get gameNoneHint =>
      'Start a solo game on the Deck, or pick a process below.';

  @override
  String gameAppId(String id) {
    return 'AppID $id';
  }

  @override
  String gameSource(String source) {
    return 'Detected via: $source';
  }

  @override
  String get gameProcesses => 'Candidate processes';

  @override
  String get gameNoProcesses => 'No candidate process.';

  @override
  String get gameShowAll => 'Show all my processes';

  @override
  String get gameRecommended => 'Recommended';

  @override
  String gameScore(int score) {
    return 'score $score';
  }

  @override
  String gameAttach(String name, int pid) {
    return 'Attach to $name ($pid)';
  }

  @override
  String gameAttached(String name, int pid) {
    return 'Attached to $name (PID $pid)';
  }

  @override
  String get gameNotAttached => 'No process attached';

  @override
  String get gameAttachDone => 'Attached. Previous results were cleared.';

  @override
  String guardBanner(String reasons) {
    return 'Anti-cheat detected ($reasons): writes are blocked by the Deck. Solo offline games only.';
  }

  @override
  String get needAttach => 'Attach a process first in the Game tab.';

  @override
  String get goToGame => 'Go to Game';

  @override
  String get newScanTitle => 'New scan';

  @override
  String get nextScanTitle => 'Next scan';

  @override
  String get scanType => 'Value type';

  @override
  String get scanComparison => 'Comparison';

  @override
  String get cmpExact => 'Exact value';

  @override
  String get cmpBetween => 'Between';

  @override
  String get cmpUnknown => 'Unknown value';

  @override
  String get modeExact => 'Equal to';

  @override
  String get modeChanged => 'Changed';

  @override
  String get modeUnchanged => 'Unchanged';

  @override
  String get modeIncreased => 'Increased';

  @override
  String get modeDecreased => 'Decreased';

  @override
  String get modeBetween => 'Between';

  @override
  String get modeIncreasedBy => 'Increased by';

  @override
  String get modeDecreasedBy => 'Decreased by';

  @override
  String get scanValue => 'Value';

  @override
  String get scanMin => 'Min';

  @override
  String get scanMax => 'Max';

  @override
  String get scanFloatMode => 'Precision (floats)';

  @override
  String get fmExact => 'Exact';

  @override
  String get fmRounded => 'Rounded';

  @override
  String get fmExtreme => 'Extreme';

  @override
  String get fmTruncated => 'Truncated';

  @override
  String get scanPause => 'Pause the game during the scan';

  @override
  String get scanPauseHint =>
      'More stable values; the game resumes when the scan ends.';

  @override
  String get scanStart => 'Start scan';

  @override
  String get scanRunning => 'Scanning…';

  @override
  String get scanCancel => 'Cancel scan';

  @override
  String scanDone(int count) {
    return 'Scan done: $count results';
  }

  @override
  String scanDonePaused(int count) {
    return 'Scan done: $count results (game paused during the scan)';
  }

  @override
  String get scanCancelled => 'Scan cancelled: previous results kept.';

  @override
  String scanFailed(String message) {
    return 'Scan failed: $message';
  }

  @override
  String scanRound(int round, int count, String type) {
    return 'Round $round: $count results ($type)';
  }

  @override
  String get scanUndo => 'Undo last round';

  @override
  String get scanReset => 'Reset';

  @override
  String get scanResetConfirm => 'Clear all results and start over?';

  @override
  String get scanNew => 'New scan';

  @override
  String get noModes => 'The Deck offers no mode yet.';

  @override
  String get valErrEmpty => 'Enter a value.';

  @override
  String get valErrNumber => 'Invalid number.';

  @override
  String valErrRange(String type, String min, String max) {
    return 'Out of range for $type ($min to $max).';
  }

  @override
  String valErrRangeFloat(String type) {
    return 'Out of range for $type.';
  }

  @override
  String get valErrFinite => 'A finite value is required (no NaN or infinity).';

  @override
  String get valErrHex => 'Hex bytes expected, e.g. “de ad be ef”.';

  @override
  String get valErrWildcard => 'Wildcard “??” is not supported here.';

  @override
  String get valErrTooLong => 'Pattern too long (256 bytes at most).';

  @override
  String get valErrMinMax => 'Min must be less than or equal to max.';

  @override
  String get resultsNone => 'No results. Start a scan.';

  @override
  String resultsHeader(int total, String type) {
    return '$total results · $type';
  }

  @override
  String resultsPrev(String prev) {
    return 'before: $prev';
  }

  @override
  String get resultsUnreadable => 'unreadable';

  @override
  String resultsSelected(int count) {
    return '$count selected';
  }

  @override
  String get resultsWriteSelected => 'Write selection';

  @override
  String get resultsWriteAll => 'Write all results';

  @override
  String resultsWriteAllTooMany(int total, int max) {
    return 'Too many results ($total): refine with a next scan first (max $max).';
  }

  @override
  String get resultsLoadingAll => 'Loading addresses…';

  @override
  String get actionWrite => 'Write a value';

  @override
  String get actionWatch => 'Add to watchlist';

  @override
  String get watchAdded => 'Added to watchlist';

  @override
  String get watchFull => 'Watchlist full or address already watched.';

  @override
  String get watchEmpty =>
      'Watchlist is empty. Add addresses from the results.';

  @override
  String get watchLabel => 'Label';

  @override
  String get watchRename => 'Rename';

  @override
  String get watchRemove => 'Remove';

  @override
  String get watchAddManual => 'Add an address';

  @override
  String get watchAddr => 'Address (0x…)';

  @override
  String get watchAddrInvalid => 'Invalid hex address.';

  @override
  String get writeTitle => 'Write';

  @override
  String writeTarget(int count, String type) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count addresses',
      one: '1 address',
    );
    return '$_temp0 · $type';
  }

  @override
  String get writeNewValue => 'New value';

  @override
  String get writeButton => 'Write';

  @override
  String writeDone(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count addresses written',
      one: '1 address written',
    );
    return '$_temp0';
  }

  @override
  String get writeExecTitle => 'Executable region';

  @override
  String get writeExecBody =>
      'At least one address is in an executable code region. Writing there may crash the game. Write anyway?';

  @override
  String get writeExecConfirm => 'Write anyway';

  @override
  String get writeGuardTitle => 'Write refused';

  @override
  String writeGuardBody(String reasons) {
    return 'The Deck blocked the write: $reasons.';
  }

  @override
  String get writeGuardConfirm => 'I confirm this is a solo offline game.';

  @override
  String get writePartialTitle => 'Partial write';

  @override
  String writePartialBody(int written, int requested) {
    return '$written of $requested addresses written. Failures:';
  }

  @override
  String get reasonEfault => 'unreadable address';

  @override
  String get reasonGuard => 'blocked by a guard';

  @override
  String get reasonOutside => 'outside a writable region';

  @override
  String get settingsDeck => 'Paired Deck';

  @override
  String get settingsSecure => 'Encrypted (TLS, pinned certificate)';

  @override
  String get settingsInsecure => 'Unencrypted';

  @override
  String settingsFingerprint(String fp) {
    return 'Fingerprint: $fp';
  }

  @override
  String get settingsForget => 'Forget this Deck and pair again';

  @override
  String get settingsForgetConfirm =>
      'Forget this Deck? You will need to scan its QR code again.';

  @override
  String get settingsAbout => 'About';

  @override
  String get settingsAboutBody =>
      'Action ReDeck — free software under the GPL v3 or later. For local solo games only: no anti-cheat bypass, no online games.';

  @override
  String get navCheats => 'Cheats';

  @override
  String get cheatsTitle => 'Cheat tables';

  @override
  String get cheatsNoGame => 'Start a game to see its tables.';

  @override
  String get settingsArtCdn => 'Images from the Steam CDN';

  @override
  String get settingsArtCdnHint =>
      'If the Deck lacks the game\'s image, the phone downloads it from Valve (the AppID is then sent).';

  @override
  String get settingsPauseDefault => 'Pause during scan by default';

  @override
  String get settingsLicenses => 'Licenses';

  @override
  String get gameChipAnticheat => 'Anti-cheat';

  @override
  String get writeExecAck => 'I understand the risk';

  @override
  String guardBannerAllowed(String reasons) {
    return 'Anti-cheat detected ($reasons): writes allowed by the Deck, confirmation required each time. Solo offline games only.';
  }

  @override
  String get resultsWatchSelected => 'Watch';

  @override
  String get resultsLive => 'live';

  @override
  String watchAddedN(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count addresses added to the watchlist',
      one: '1 address added to the watchlist',
    );
    return '$_temp0';
  }

  @override
  String get pairSecureNote =>
      'Encrypted connection, certificate verified by fingerprint.';

  @override
  String get errForbiddenNotGame =>
      'This process is not part of the detected game: the Deck refuses to attach to it. For a non-Steam game, restart the daemon with \"redeck serve --allow-any-process\".';

  @override
  String get errForbiddenSteam =>
      'The Steam client and its runtime are always refused (this protects your Steam session).';

  @override
  String get errForbidden => 'Process refused by the Deck.';

  @override
  String get errStateChanged =>
      'The session changed while the scan was being prepared (another device?). State reloaded; check it and try again.';

  @override
  String get errStorage =>
      'Not enough space on the Deck for this scan. Free some disk space on the Deck, or start with an exact value to reduce the number of results.';

  @override
  String get errUndoUnavailable =>
      'Undo is not possible after a very large scan: the previous results were not kept.';

  @override
  String get procNotAttachableGame =>
      'Not part of the detected game: attach refused';

  @override
  String get onlineOnlyBanner =>
      'Game only played online against other players: not supported.';

  @override
  String get procNotAttachableOnline =>
      'Online game against other players: always refused';

  @override
  String get procNotAttachableSteam =>
      'Steam client or runtime: always refused';

  @override
  String get allowAnyBanner =>
      'The daemon accepts any process (--allow-any-process). The Steam client is still refused.';

  @override
  String get settingsAllowAny => 'The daemon accepts any process';

  @override
  String get settingsAllowAnyHint =>
      '--allow-any-process is on on the Deck: attach is no longer limited to the detected game. Restart \"redeck serve\" without it to return to safe mode.';

  @override
  String get valErrTooLongText =>
      'Text too long (256 characters and 1024 bytes at most).';

  @override
  String get valErrWildcardEdge =>
      'The first and last bytes cannot be « ?? » wildcards.';

  @override
  String valErrLength(int size) {
    return 'The value must be exactly $size bytes long (searched length).';
  }

  @override
  String bytesCount(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count bytes',
      one: '1 byte',
    );
    return '$_temp0';
  }

  @override
  String bytesCountOf(int count, int size) {
    return '$count / $size bytes';
  }

  @override
  String get typeText => 'text';

  @override
  String get typeTextUtf8 => 'text UTF-8';

  @override
  String get typeTextUtf16 => 'text UTF-16';

  @override
  String get typeBytes => 'bytes';

  @override
  String get scanText => 'Text';

  @override
  String get scanIgnoreCase => 'Ignore case';

  @override
  String get scanIgnoreCaseHint => 'ASCII letters only (A = a, but É ≠ é).';

  @override
  String get scanBytesHint => 'e.g. 48 8B 05';

  @override
  String get scanBytesHintWildcards => 'e.g. 48 8B ?? ?? 05 (?? = any byte)';

  @override
  String get actionFreeze => 'Freeze';

  @override
  String get actionUnfreeze => 'Unfreeze';

  @override
  String get resultsFreezeSelected => 'Freeze';

  @override
  String get freezeButton => 'Freeze';

  @override
  String freezeDone(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values frozen',
      one: '1 value frozen',
    );
    return '$_temp0';
  }

  @override
  String freezeCleared(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values unfrozen',
      one: '1 value unfrozen',
      zero: 'No active freeze',
    );
    return '$_temp0';
  }

  @override
  String get freezeClearAll => 'Unfreeze all';

  @override
  String freezeTooMany(int max) {
    return 'Too many frozen values: $max at most.';
  }

  @override
  String freezeActive(String value) {
    return 'Frozen at $value';
  }

  @override
  String freezeAgain(String value) {
    return 'Freeze again at $value';
  }

  @override
  String freezeFailing(String reason, int failures) {
    return 'Freeze failing: $reason ($failures/10)';
  }

  @override
  String get freezeExecBody =>
      'At least one address is in an executable code region. Freezing rewrites this memory continuously and may crash the game. Freeze anyway?';

  @override
  String get freezeExecConfirm => 'Freeze anyway';

  @override
  String get freezeErrExec => 'executable region';

  @override
  String get freezeErrPermission => 'permission denied';

  @override
  String get freezeRemovedFailures =>
      'Freeze removed: 10 writes in a row failed.';

  @override
  String get freezeRemovedProcessLost => 'Freezes removed: the game exited.';

  @override
  String get freezeRemovedDetached =>
      'Freezes removed: detached from the process.';

  @override
  String get freezeRemovedGameChanged => 'Freezes removed: the game changed.';

  @override
  String get freezeRemovedGuard => 'Freezes removed: anti-cheat detected.';

  @override
  String get freezeRemovedShutdown =>
      'Freezes removed: Action ReDeck stopped on the Deck.';

  @override
  String get freezeRemovedOther => 'Freeze removed by the Deck.';

  @override
  String get writeFreeze => 'Freeze this value';

  @override
  String writeFreezeHint(int ms) {
    return 'Rewritten every $ms ms until unfrozen.';
  }

  @override
  String get errFreezeRegion =>
      'Freeze refused: an address is not in a writable region.';

  @override
  String get errFreezeWildcard =>
      'Cannot freeze a pattern with « ?? » wildcards.';

  @override
  String get watchSynced => 'List saved on the Deck';

  @override
  String get watchSyncing => 'Syncing with the Deck…';

  @override
  String get watchSyncError => 'Not saved on the Deck (local copy)';

  @override
  String get watchLocal => 'Local copy on this phone';

  @override
  String get watchUnresolved => 'unresolved address';

  @override
  String watchUseSavedAddr(String addr) {
    return 'Use $addr for this session';
  }

  @override
  String get settingsFreezeInterval => 'Freeze interval';

  @override
  String settingsFreezeIntervalValue(int ms) {
    return 'Every $ms ms (applies to the next freeze)';
  }

  @override
  String get settingsFreezeIntervalInvalid => 'Between 50 and 5000 ms.';

  @override
  String get gameDetach => 'Detach';

  @override
  String gameDetachConfirmTitle(String name) {
    return 'Detach from $name?';
  }

  @override
  String gameDetachConfirmFreezes(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'The $count active freezes will be removed.',
      one: 'The active freeze will be removed.',
    );
    return '$_temp0';
  }

  @override
  String get gameDetachConfirmScan =>
      'The running scan will be cancelled (the game is never left paused).';

  @override
  String get gameDetachDone => 'Detached. The game keeps running normally.';

  @override
  String get gameAttachedChip => 'Attached';

  @override
  String get gameAttachedHint =>
      'Session active: scans, writes and freezes available.';

  @override
  String get gameNotAttachedHint =>
      'Pick the game\'s process, then \"Attach\".';

  @override
  String get typeAll => 'All';

  @override
  String get typeHelpTitle => 'Value types';

  @override
  String get typeHelpBody =>
      '\"All\" searches every numeric type at once: each result then shows its real type. Use it when you don\'t know the type.\n\nint8, int16, int32, int64: integers of 1, 2, 4 and 8 bytes (int32 = 4-byte integer, the most common).\nuint8 … uint64: same sizes, unsigned. For a positive value, signed or unsigned makes no difference (same bytes); only negative or very large numbers differ.\n\nfloat32 (float) and float64 (double): decimal numbers of 4 and 8 bytes (Cheat Engine names in parentheses).';

  @override
  String get scanAllNoUnknown =>
      'Unknown value: pick a specific type (int32, float…); \"All\" does not offer it.';

  @override
  String get valErrAll => 'Decimal number expected (e.g. 8169 or 12.5).';

  @override
  String get zeroTitle => 'No results';

  @override
  String get zeroBody =>
      'This scan kept no address. Things to try:\n• use the \"All\" type or another type;\n• check that the value really changed in the game before scanning again;\n• start over from an unknown value, then \"increased\" / \"decreased\": the shown value may differ from the stored one, or be protected.';

  @override
  String get zeroNewAll => 'New scan with All';

  @override
  String get zeroUndo => 'Undo (go back)';

  @override
  String watchUnresolvedCount(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count unresolved entries: their addresses come from another game session.',
      one: '1 unresolved entry: its address comes from another game session.',
    );
    return '$_temp0';
  }

  @override
  String get watchUseAll => 'Use all addresses for this session';

  @override
  String get watchUseRiskTitle => 'Addresses from another session';

  @override
  String get watchUseRiskBody =>
      'These addresses were saved during another session of the game. If the game was restarted, they may point to other data: reading is harmless, but writing or freezing may corrupt your save or crash the game. Check the values read before any write.';

  @override
  String watchUseAllConfirm(int count) {
    return 'Use the $count addresses';
  }

  @override
  String get errSessionChanged =>
      'The game was restarted or detached meanwhile: these addresses are no longer valid. Nothing was sent.';

  @override
  String get errUnresolved =>
      'This value cannot be found right now. Load a save in the game, then try again.';

  @override
  String get cheatsUpdateTitle => 'Update needed on the Deck';

  @override
  String get cheatsUpdateBody =>
      'Update Action ReDeck on the Deck to use cheat tables here.';

  @override
  String get cheatsNoTables =>
      'No table for this game. Import a .CT file (Cheat Engine table) saved on this phone.';

  @override
  String get cheatsImport => 'Import a .CT table';

  @override
  String get cheatsImporting => 'Importing…';

  @override
  String cheatsImported(String name) {
    return 'Table “$name” imported';
  }

  @override
  String get cheatsLoadFailed => 'Cannot read the tables from the Deck.';

  @override
  String get tableUnnamed => 'Unnamed table';

  @override
  String tableCountPatches(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count on/off cheats',
      one: '1 on/off cheat',
    );
    return '$_temp0';
  }

  @override
  String tableCountValues(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values',
      one: '1 value',
    );
    return '$_temp0';
  }

  @override
  String tableCountUnsupported(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count unsupported items',
      one: '1 unsupported item',
    );
    return '$_temp0';
  }

  @override
  String get tableErrTooLarge => 'This file is too large for a cheat table.';

  @override
  String get tableErrUnreadable =>
      'Cannot read this file. Copy it to the phone, then try again.';

  @override
  String get tableErrNoPicker => 'This phone has no file picker.';

  @override
  String get tableErrNotSaved => 'The file could not be saved there.';

  @override
  String get tableErrInvalid =>
      'This file is not a readable Cheat Engine table. Pick a .CT file.';

  @override
  String tableErrTooMany(int max) {
    return 'There are already $max tables for this game, which is the maximum. Delete one first.';
  }

  @override
  String get tableErrGone =>
      'This table is no longer on the Deck. Import it again in the Cheats tab.';

  @override
  String get tableErrGeneric =>
      'The Deck could not do this. Try again; if it keeps failing, restart Action ReDeck on the Deck.';

  @override
  String get tableErrScan =>
      'A search is already running. Wait for it to finish, then try again.';

  @override
  String get tableErrNotAttached =>
      'The game is not attached. Go to the Game tab, tap “Attach”, then try again.';

  @override
  String get tableErrProcessLost =>
      'The game has stopped. Start it again, attach it in the Game tab, then try again.';

  @override
  String get tableErrPermission =>
      'The Deck denies access to the game\'s memory. Restart Action ReDeck on the Deck, then try again.';

  @override
  String get tableErrDelete =>
      'An active cheat could not be turned off, so the table is kept. Close the game, then delete it.';

  @override
  String get tableDelete => 'Delete table';

  @override
  String tableDeleteTitle(String name) {
    return 'Delete “$name”?';
  }

  @override
  String get tableDeleteBody =>
      'Its active cheats will be turned off. Values already in the watchlist stay.';

  @override
  String get tableDeleted => 'Table deleted';

  @override
  String get tableExport => 'Save a copy (.CT)';

  @override
  String get tableExported => 'File saved';

  @override
  String get tableTruncated =>
      'This table is very large: only the beginning is shown.';

  @override
  String get tableAttachHint =>
      'Attach the game (Game tab) to use these cheats and read the values.';

  @override
  String get tablePatchesHint =>
      'Update Action ReDeck on the Deck to turn these cheats on.';

  @override
  String get tableNothingUsable => 'Nothing in this table can be used for now.';

  @override
  String tableUnsupportedTitle(int count) {
    return 'Not supported ($count)';
  }

  @override
  String get tableUnsupportedHint =>
      'These items are never run. They stay in the original file.';

  @override
  String get tableUnsupportedLine => 'Line concerned in the table';

  @override
  String get patchOn => 'On';

  @override
  String get patchOff => 'Off';

  @override
  String get patchMismatch =>
      'Made for another version of the game: cannot be turned on here.';

  @override
  String get patchUnavailable => 'Unavailable: the game is not attached.';

  @override
  String get patchNotFound =>
      'Unavailable: the part of the game to change is not loaded.';

  @override
  String patchEnabled(String name) {
    return '“$name” is on';
  }

  @override
  String patchDisabled(String name) {
    return '“$name” is off, the game is back to normal';
  }

  @override
  String patchConfirmTitle(String name) {
    return 'Turn on “$name”?';
  }

  @override
  String get patchConfirmBody =>
      'This cheat changes the game\'s program while it runs, in memory only: the game\'s files are not touched.\n\n• Before changing anything, the Deck checks that the cheat matches your version of the game.\n• The game is put back as it was when you turn the cheat off or detach the game.\n• The game may crash: save your progress first.\n\nThis is asked only once per table. Only use tables from a source you trust.';

  @override
  String get patchConfirmOk => 'Turn on';

  @override
  String patchRefusedTitle(String name) {
    return '“$name” was not turned on';
  }

  @override
  String patchNotDisabledTitle(String name) {
    return '“$name” was not turned off';
  }

  @override
  String get patchErrMismatch =>
      'This table was made for another version of the game. Nothing was changed. Look for a table for your version.';

  @override
  String get patchErrMismatchOff =>
      'The game no longer contains what the cheat put there, so the Deck leaves it alone. To start clean, restart the game.';

  @override
  String get patchErrNotFound =>
      'The place to change was not found in the game. Either the table was made for another version, or this part of the game is not loaded yet: load a save, then try again.';

  @override
  String get patchErrAmbiguous =>
      'Several places in the game match this cheat. There is no way to tell which one is right, so nothing was changed.';

  @override
  String get patchRestoreFailed =>
      'A cheat could not be turned off cleanly: the game is still modified. Restart the game to get back to normal.';

  @override
  String get valueNotLocatable =>
      'Unknown position: it depends on an unsupported script.';

  @override
  String get valueSearchable => 'Position to be found';

  @override
  String get valueWatched => 'In the watchlist';

  @override
  String valueAddAll(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Add the $count values to the watchlist',
      one: 'Add the value to the watchlist',
    );
    return '$_temp0';
  }

  @override
  String valuesAdded(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values added to the watchlist',
      one: '1 value added to the watchlist',
    );
    return '$_temp0';
  }

  @override
  String valuesSkipped(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Watchlist full: $count values were not added.',
      one: 'Watchlist full: 1 value was not added.',
    );
    return '$_temp0';
  }

  @override
  String valuesRestored(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values found again',
      one: '1 value found again',
    );
    return '$_temp0';
  }

  @override
  String get locateTitle => 'Find the values';

  @override
  String locateCardBody(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count values of this table move each time the game starts. Give just one you can see on screen to find them all.',
      one:
          '1 value of this table moves each time the game starts. Give its current value to find it.',
    );
    return '$_temp0';
  }

  @override
  String get locateCardDone => 'These values are in your watchlist.';

  @override
  String get locateSeeWatch => 'See the watchlist';

  @override
  String get locateAgain => 'Find again';

  @override
  String get locateIntro =>
      'Pick a value you can see in the game right now (gold, for example), then type the number shown.';

  @override
  String get locateWhich => 'Which value can you see?';

  @override
  String get locateNumber => 'Number shown in the game';

  @override
  String get locatePick => 'Pick a value.';

  @override
  String get locateTwice => 'This value is already picked.';

  @override
  String get locateAddKnown => 'Add another visible value';

  @override
  String get locateRemoveKnown => 'Remove this row';

  @override
  String get locateSearch => 'Search';

  @override
  String get locateSearching =>
      'Searching the game\'s memory… (30 seconds at most)';

  @override
  String get locateNone =>
      'Nothing found. Check that the number is still the same in the game, type it without spaces or thousands separators, or try another value.';

  @override
  String get locateOne => 'Found! Check that these numbers match the game.';

  @override
  String get locateChosen => 'Check that these numbers match the game.';

  @override
  String get locateMany =>
      'Several places match. Add a second value you can see in the game to find the right one.';

  @override
  String get locateManyPick => 'Or pick the list that looks like your game:';

  @override
  String get locateManyMore => 'There are more, not shown.';

  @override
  String locateCandidate(int n) {
    return 'Candidate $n';
  }

  @override
  String get locateBack => 'See the other candidates';

  @override
  String locateUse(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Use these $count values',
      one: 'Use this value',
    );
    return '$_temp0';
  }

  @override
  String get locateErrTimeout =>
      'The search took too long. Add a second value, or try again at a quiet moment in the game.';

  @override
  String get locateErrRefused =>
      'The Deck cannot search with these values. Check the numbers typed or pick another value.';

  @override
  String get stalePrevious => 'Previous session';

  @override
  String staleBanner(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'The game was restarted: $count values have moved. They are neither read nor changed until they are found again.',
      one:
          'The game was restarted: 1 value has moved. It is neither read nor changed until it is found again.',
    );
    return '$_temp0';
  }

  @override
  String get staleFind => 'Find again';

  @override
  String staleNoSource(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count values do not come from a table: search for them again with a scan, or import their table in the Cheats tab.',
      one:
          '1 value does not come from a table: search for it again with a scan, or import its table in the Cheats tab.',
    );
    return '$_temp0';
  }

  @override
  String staleRemove(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Remove these $count values',
      one: 'Remove this value',
    );
    return '$_temp0';
  }

  @override
  String staleRemoveConfirm(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Remove $count values from the watchlist?',
      one: 'Remove 1 value from the watchlist?',
    );
    return '$_temp0';
  }

  @override
  String get staleExplain =>
      'This value was found before the game was last started. It has moved since, so the old address is no longer used.';

  @override
  String get watchExport => 'Save the watchlist as .CT';

  @override
  String get reasonCtInjection =>
      'Adds new code to the game in a way the Deck cannot reproduce.';

  @override
  String get reasonCtLua => 'Lua script: never run.';

  @override
  String get reasonCtAsm => 'Contains instructions the Deck cannot translate.';

  @override
  String get reasonCtSymbol =>
      'Depends on a marker this table does not define.';

  @override
  String get reasonCtNoOriginal =>
      'Does not say how to put the game back: it could not be turned off.';

  @override
  String get reasonCtType =>
      'Value type specific to Cheat Engine, not supported yet.';

  @override
  String get reasonCtSyntax => 'Written in a way the Deck does not understand.';

  @override
  String get reasonCtTooLarge => 'Too large to be used safely.';

  @override
  String get reasonCtForms => 'Cheat Engine windows: not relevant here.';

  @override
  String get reasonCtStructures =>
      'Structure descriptions for Cheat Engine: not used.';

  @override
  String get reasonCtFiles => 'Files attached to the table: never opened.';

  @override
  String get reasonCtSymbols =>
      'Markers stored separately in the table: not used.';

  @override
  String get reasonCtCodeList => 'List of code snippets: not used.';

  @override
  String get reasonCtUnknown => 'Unknown to Action ReDeck: left aside.';

  @override
  String get patchNotChecked => 'Being checked…';

  @override
  String get patchPattern =>
      'Not found in the game: another version, or no save loaded yet.';

  @override
  String get patchAmbiguous => 'Unavailable: several places in the game match.';

  @override
  String patchErrOverlap(String name) {
    return 'This cheat changes the same part of the game as “$name”, which is on. Turn off “$name” first.';
  }

  @override
  String get patchErrOverlapOther =>
      'Another cheat that is on changes the same part of the game. Turn it off first.';

  @override
  String get patchErrShared =>
      'This part of the game cannot be changed safely. Nothing was done.';

  @override
  String get patchErrTimeout =>
      'The Deck took too long to find the place to change. Try again at a quiet moment in the game.';

  @override
  String patchOffConfirmTitle(String name) {
    return 'Turn off “$name”?';
  }

  @override
  String get patchOffConfirmBody =>
      'This cheat was already in place when Action ReDeck started on the Deck. Turning it off puts the game\'s program back as it was, while it runs. Save your progress first: the game may crash.';

  @override
  String get patchOffConfirmOk => 'Turn off';

  @override
  String detachRestoreFailed(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'Detached, but $count cheats could not be removed: they stay on. Restart the game to clear them.',
      one:
          'Detached, but 1 cheat could not be removed: it stays on. Restart the game to clear it.',
    );
    return '$_temp0';
  }

  @override
  String get locateErrBusy =>
      'The Deck is already searching for values, maybe for another device. Wait a few seconds, then try again.';

  @override
  String get keepAction => 'Keep after a restart';

  @override
  String get keepExplain =>
      'The game stores these values somewhere else every time it starts. By comparing two starts, the Deck can learn to find them by itself: you will have to restart the game once.';

  @override
  String keepMax(int max) {
    return 'At most $max values at a time.';
  }

  @override
  String keepStart(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Keep these $count values',
      one: 'Keep this value',
      zero: 'Choose a value',
    );
    return '$_temp0';
  }

  @override
  String keepOffer(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count values will have to be found again the next time the game starts.',
      one: '1 value will have to be found again the next time the game starts.',
    );
    return '$_temp0';
  }

  @override
  String get keepRunning => 'Step 1 of 2: searching…';

  @override
  String get keepRunningBody =>
      'One minute at most. Stay at a quiet moment in the game, without loading a save.';

  @override
  String get keepStep1Title => 'First step done';

  @override
  String get keepRestartBody =>
      'Save your progress, restart the game, then come back here: the rest takes a minute.';

  @override
  String get keepWaitTitle => '1 restart to do';

  @override
  String get keepWaitDone => 'I have restarted the game';

  @override
  String get keepFindTitle => 'Step 2 of 2';

  @override
  String get keepFindBody =>
      'The game was restarted. Load your save, then type one number you can see in the game.';

  @override
  String get keepFindByHand =>
      'The game was restarted. Load your save, then find these values again with a scan.';

  @override
  String get keepFindGo => 'Find and finish';

  @override
  String get keepVerifyBody =>
      'The values were found again. All that is left is to finish.';

  @override
  String get keepFinish => 'Finish';

  @override
  String get keepDoneTitle => 'Permanent address found';

  @override
  String keepDoneBody(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count values will now show up by themselves in every session.',
      one: '1 value will now show up by itself in every session.',
    );
    return '$_temp0';
  }

  @override
  String get keepNoneTitle => 'Nothing found this time';

  @override
  String keepNoneBody(String names) {
    return 'The Deck found no permanent address for: $names. Your watchlist has not changed. Another try, with several values at once, may work.';
  }

  @override
  String keepNoneFor(String names) {
    return 'No permanent address found for: $names. These values stay as they were.';
  }

  @override
  String get keepNotSaved =>
      'Not saved on the Deck yet. Check the connection, then tap “Retry” in the Watchlist.';

  @override
  String get keepPartialTitle => 'Some values are missing';

  @override
  String keepPartialBody(String names) {
    return 'Not found again yet: $names. If you finish without them, keeping them will take another restart of the game.';
  }

  @override
  String get keepPartialLater => 'Find them first';

  @override
  String get keepPartialOk => 'Finish without them';

  @override
  String get keepScanTitle => 'To find with a scan';

  @override
  String get keepScanBody =>
      'Search for each value in the Scan tab with the type shown. In the results, tap the right line, then “This is …”.';

  @override
  String get keepScanGo => 'Go to the scan';

  @override
  String keepThisIs(String name) {
    return 'This is “$name”';
  }

  @override
  String keepFoundOne(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Found. $count left.',
      one: 'Found. 1 left.',
    );
    return '$_temp0';
  }

  @override
  String get keepAbandon => 'Give up';

  @override
  String get keepAbandonBody =>
      'Give up? The values stay in the watchlist, but they will have to be found again every time the game starts.';

  @override
  String get keepLost =>
      'Not found for now. Load your save. If nothing changes, the game may have been updated.';

  @override
  String get keepSameTitle => 'The game has not been restarted yet';

  @override
  String get keepSameProcess =>
      'Quit the game completely, start it again, then come back here.';

  @override
  String get keepNoGameTitle => 'No game running';

  @override
  String get keepNoGameBody =>
      'Start the game on the Deck and load your save, then try again.';

  @override
  String get keepErrTitle => 'The search stopped';

  @override
  String get keepErrFailed =>
      'The Deck could not finish. Nothing changed in your watchlist: try again at a quiet moment in the game.';

  @override
  String get keepErrTimeout =>
      'The Deck took too long. Nothing changed in your watchlist: try again at a quiet moment in the game, or with fewer values.';

  @override
  String get keepErrGone =>
      'This search is no longer on the Deck. Start again with “Keep after a restart”.';

  @override
  String get keepErrNoPath =>
      'No value is where it was expected. Nothing changed in your watchlist, and the search is kept. Check the values in the watchlist: if they are wrong, tap “Find again”, then retry. If they are right, give up this search and make a new one.';

  @override
  String get keepErrChanged =>
      'The game was restarted in the meantime. Nothing changed in your watchlist: try again.';

  @override
  String get freezeErrUnresolved => 'not found for now';

  @override
  String get makeAction => 'Make a cheat';

  @override
  String get makeTitle => 'Make a cheat';

  @override
  String get makeTable => 'My cheats';

  @override
  String get makeHint =>
      'No table for this game? Make your own cheats: search for a value, tap it in the results, then “Make a cheat”.';

  @override
  String makePlay(String name) {
    return 'Go back to the game and make “$name” change: lose some, gain some. What changes it will show up here. Nothing is modified in the game for now.';
  }

  @override
  String get makeChoose =>
      'This is what changes the value in the game. Tap the one you want to modify. You can keep playing to find more.';

  @override
  String get makeUp => 'Makes the value go up';

  @override
  String get makeDown => 'Makes the value go down';

  @override
  String get makeBoth => 'Makes the value go up and down';

  @override
  String get makeSame => 'Writes the value again, unchanged';

  @override
  String makeHits(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Seen $count times',
      one: 'Seen once',
    );
    return '$_temp0';
  }

  @override
  String get makeAlone => 'Only touches this value';

  @override
  String makeShared(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Also changes $count other values',
      one: 'Also changes another value',
    );
    return '$_temp0';
  }

  @override
  String makeSharedHelp(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'Careful: the game also uses it for $count other values, maybe those of enemies. The cheat will act on all of them.',
      one:
          'Careful: the game also uses it for another value, maybe an enemy\'s. The cheat will act on both.',
    );
    return '$_temp0';
  }

  @override
  String get makeOwn =>
      'This is one of your active cheats: turn it off to make another one here';

  @override
  String get makeUnusable => 'Cannot be turned into a cheat';

  @override
  String get makeEnded =>
      'The Deck has stopped watching. You can still choose below.';

  @override
  String get makeTooFrequent =>
      'The game writes this value all the time: the Deck stopped watching so as not to slow it down.';

  @override
  String get makeAgain => 'Watch again';

  @override
  String get makeWhat => 'What should the cheat do?';

  @override
  String get effectNoDecrease => 'Never goes down';

  @override
  String get effectNoDecreaseHelp =>
      'Gains go through, losses are cancelled. Ideal for health or money.';

  @override
  String get effectNoIncrease => 'Never goes up';

  @override
  String get effectNoIncreaseHelp =>
      'Drops go through, rises are cancelled. For a cooldown or an alert level.';

  @override
  String get effectBlock => 'Never changes';

  @override
  String get effectBlockHelp =>
      'This part of the game no longer changes anything, up or down.';

  @override
  String get effectMultiply => 'Multiplied gains';

  @override
  String get effectMultiplyHelp =>
      'What you gain is multiplied, losses stay normal.';

  @override
  String get effectSet => 'Fixed value';

  @override
  String get effectSetHelp =>
      'Whenever it changes, the game always puts this value.';

  @override
  String get effectFactor => 'Multiply by';

  @override
  String get effectFactorHelp => 'From 2 to 1000';

  @override
  String get effectValue => 'Value';

  @override
  String get makeName => 'Name of the cheat';

  @override
  String get makeCreate => 'Make this cheat';

  @override
  String makeDone(String name) {
    return '“$name” is ready. Turn it on whenever you like.';
  }

  @override
  String get makeRefused => 'This cheat was not made';

  @override
  String makeUnfreeze(String name) {
    return '“$name” is frozen: the game cannot change it. It has to be released first.';
  }

  @override
  String makeDelete(String name) {
    return 'Delete the cheat “$name”? If it is on, the game is put back as it was.';
  }

  @override
  String makeAll(int count) {
    return 'A cheat for each of the $count values';
  }

  @override
  String get makeAllHelp =>
      'Useful when they change together and you do not know which one matters.';

  @override
  String makeStep(int index, int count) {
    return 'Value $index of $count';
  }

  @override
  String get makeSkip => 'Skip';

  @override
  String get makeFinish => 'Finish';
}
