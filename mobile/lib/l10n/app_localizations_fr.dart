// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for French (`fr`).
class AppLocalizationsFr extends AppLocalizations {
  AppLocalizationsFr([String locale = 'fr']) : super(locale);

  @override
  String get appTitle => 'Action ReDeck';

  @override
  String get navGame => 'Jeu';

  @override
  String get navScan => 'Scan';

  @override
  String get navResults => 'Résultats';

  @override
  String get navWatch => 'Suivi';

  @override
  String get settings => 'Réglages';

  @override
  String get cancel => 'Annuler';

  @override
  String get ok => 'OK';

  @override
  String get retry => 'Réessayer';

  @override
  String get close => 'Fermer';

  @override
  String get save => 'Enregistrer';

  @override
  String get refresh => 'Rafraîchir';

  @override
  String get connOnline => 'Connecté';

  @override
  String get connConnecting => 'Connexion…';

  @override
  String get connOffline => 'Hors ligne, nouvelle tentative…';

  @override
  String get connUnauthorized => 'Jeton refusé : ré-appairez le Deck';

  @override
  String get connIdle => 'Non connecté';

  @override
  String get insecureBanner =>
      'Connexion non chiffrée (mode débogage --insecure-http)';

  @override
  String get pairTitle => 'Appairer un Steam Deck';

  @override
  String get pairIntro =>
      'Sur le Deck, lancez « redeck serve » puis scannez le QR code affiché, ou collez l\'URL redeck://pair… affichée sous le QR.';

  @override
  String get pairScan => 'Scanner le QR code';

  @override
  String get pairPasteLabel => 'URL d\'appairage';

  @override
  String get pairPaste => 'Coller';

  @override
  String get pairButton => 'Appairer';

  @override
  String get pairChecking => 'Vérification de la connexion…';

  @override
  String get pairInsecureTitle => 'Connexion non chiffrée';

  @override
  String get pairInsecureBody =>
      'Ce Deck a été lancé avec --insecure-http : le jeton et les données circuleront en clair sur le Wi-Fi. À réserver au débogage sur un réseau de confiance.';

  @override
  String get pairInsecureAccept => 'Continuer sans chiffrement';

  @override
  String get pairErrNotRedeck =>
      'Ce n\'est pas une URL d\'appairage redeck://pair.';

  @override
  String get pairErrVersion =>
      'Version d\'appairage non prise en charge : mettez l\'application à jour.';

  @override
  String get pairErrHost => 'Adresse IP du Deck invalide.';

  @override
  String get pairErrPort => 'Port invalide.';

  @override
  String get pairErrToken => 'Jeton invalide.';

  @override
  String get pairErrFingerprint => 'Empreinte du certificat invalide.';

  @override
  String get pairErrMissingFp => 'Empreinte du certificat absente.';

  @override
  String get pairErrScheme => 'Paramètres de sécurité incohérents.';

  @override
  String get scannerTitle => 'Scanner le QR du Deck';

  @override
  String get scannerHint => 'Visez le QR code affiché par « redeck serve ».';

  @override
  String get scannerNotRedeck => 'QR code non reconnu';

  @override
  String get errNetwork =>
      'Deck injoignable. Vérifiez le Wi-Fi et que « redeck serve » tourne.';

  @override
  String get errTimeout => 'Le Deck ne répond pas (délai dépassé).';

  @override
  String get errPinMismatch =>
      'Le certificat du Deck ne correspond pas à l\'empreinte appairée. Ré-appairez si le Deck a été réinstallé ; sinon, quelqu\'un s\'interpose peut-être.';

  @override
  String get errTls => 'Échec de la connexion sécurisée.';

  @override
  String get errBadResponse => 'Réponse inattendue du Deck.';

  @override
  String get errUnauthorized => 'Jeton refusé : ré-appairez le Deck.';

  @override
  String errGeneric(String code) {
    return 'Erreur ($code)';
  }

  @override
  String get gameNone => 'Aucun jeu détecté';

  @override
  String get gameNoneHint =>
      'Lancez un jeu solo sur le Deck, ou choisissez un processus ci-dessous.';

  @override
  String gameAppId(String id) {
    return 'AppID $id';
  }

  @override
  String gameSource(String source) {
    return 'Détection : $source';
  }

  @override
  String get gameProcesses => 'Processus candidats';

  @override
  String get gameNoProcesses => 'Aucun processus candidat.';

  @override
  String get gameShowAll => 'Afficher tous mes processus';

  @override
  String get gameRecommended => 'Recommandé';

  @override
  String gameScore(int score) {
    return 'score $score';
  }

  @override
  String gameAttach(String name, int pid) {
    return 'Attacher à $name ($pid)';
  }

  @override
  String gameAttached(String name, int pid) {
    return 'Attaché à $name (PID $pid)';
  }

  @override
  String get gameNotAttached => 'Aucun processus attaché';

  @override
  String get gameAttachDone =>
      'Attaché. Les résultats précédents ont été effacés.';

  @override
  String guardBanner(String reasons) {
    return 'Anti-cheat détecté ($reasons) : écriture bloquée par le Deck. Réservé aux jeux solo hors ligne.';
  }

  @override
  String get needAttach => 'Attachez d\'abord un processus dans l\'onglet Jeu.';

  @override
  String get goToGame => 'Aller à Jeu';

  @override
  String get newScanTitle => 'Nouveau scan';

  @override
  String get nextScanTitle => 'Scan suivant';

  @override
  String get scanType => 'Type de valeur';

  @override
  String get scanComparison => 'Comparaison';

  @override
  String get cmpExact => 'Valeur exacte';

  @override
  String get cmpBetween => 'Entre';

  @override
  String get cmpUnknown => 'Valeur inconnue';

  @override
  String get modeExact => 'Égal à';

  @override
  String get modeChanged => 'Modifiée';

  @override
  String get modeUnchanged => 'Inchangée';

  @override
  String get modeIncreased => 'Augmentée';

  @override
  String get modeDecreased => 'Diminuée';

  @override
  String get modeBetween => 'Entre';

  @override
  String get modeIncreasedBy => 'Augmentée de';

  @override
  String get modeDecreasedBy => 'Diminuée de';

  @override
  String get scanValue => 'Valeur';

  @override
  String get scanMin => 'Min';

  @override
  String get scanMax => 'Max';

  @override
  String get scanFloatMode => 'Précision (flottants)';

  @override
  String get fmExact => 'Exacte';

  @override
  String get fmRounded => 'Arrondie';

  @override
  String get fmExtreme => 'Large';

  @override
  String get fmTruncated => 'Tronquée';

  @override
  String get scanPause => 'Mettre le jeu en pause pendant le scan';

  @override
  String get scanPauseHint =>
      'Valeurs plus stables ; le jeu reprend à la fin du scan.';

  @override
  String get scanStart => 'Lancer le scan';

  @override
  String get scanRunning => 'Scan en cours…';

  @override
  String get scanCancel => 'Annuler le scan';

  @override
  String scanDone(int count) {
    return 'Scan terminé : $count résultats';
  }

  @override
  String scanDonePaused(int count) {
    return 'Scan terminé : $count résultats (jeu mis en pause pendant le scan)';
  }

  @override
  String get scanCancelled => 'Scan annulé : résultats précédents conservés.';

  @override
  String scanFailed(String message) {
    return 'Échec du scan : $message';
  }

  @override
  String scanRound(int round, int count, String type) {
    return 'Tour $round : $count résultats ($type)';
  }

  @override
  String get scanUndo => 'Annuler le dernier tour';

  @override
  String get scanReset => 'Réinitialiser';

  @override
  String get scanResetConfirm => 'Effacer tous les résultats et recommencer ?';

  @override
  String get scanNew => 'Nouveau scan';

  @override
  String get noModes => 'Le Deck ne propose aucun mode pour l\'instant.';

  @override
  String get valErrEmpty => 'Saisissez une valeur.';

  @override
  String get valErrNumber => 'Nombre invalide.';

  @override
  String valErrRange(String type, String min, String max) {
    return 'Hors limites pour $type ($min à $max).';
  }

  @override
  String valErrRangeFloat(String type) {
    return 'Hors limites pour $type.';
  }

  @override
  String get valErrFinite => 'Valeur finie requise (pas NaN ni infini).';

  @override
  String get valErrHex => 'Octets hexadécimaux attendus, ex. « de ad be ef ».';

  @override
  String get valErrWildcard => 'Joker « ?? » non pris en charge ici.';

  @override
  String get valErrTooLong => 'Motif trop long (256 octets au plus).';

  @override
  String get valErrMinMax => 'Min doit être inférieur ou égal à max.';

  @override
  String get resultsNone => 'Aucun résultat. Lancez un scan.';

  @override
  String resultsHeader(int total, String type) {
    return '$total résultats · $type';
  }

  @override
  String resultsPrev(String prev) {
    return 'avant : $prev';
  }

  @override
  String get resultsUnreadable => 'illisible';

  @override
  String resultsSelected(int count) {
    return '$count sélectionnés';
  }

  @override
  String get resultsWriteSelected => 'Écrire la sélection';

  @override
  String get resultsWriteAll => 'Écrire tous les résultats';

  @override
  String resultsWriteAllTooMany(int total, int max) {
    return 'Trop de résultats ($total) : affinez d\'abord avec un scan suivant (maximum $max).';
  }

  @override
  String get resultsLoadingAll => 'Chargement des adresses…';

  @override
  String get actionWrite => 'Écrire une valeur';

  @override
  String get actionWatch => 'Ajouter au suivi';

  @override
  String get watchAdded => 'Ajouté au suivi';

  @override
  String get watchFull => 'Liste de suivi pleine ou adresse déjà suivie.';

  @override
  String get watchEmpty =>
      'Liste de suivi vide. Ajoutez des adresses depuis les résultats.';

  @override
  String get watchLabel => 'Libellé';

  @override
  String get watchRename => 'Renommer';

  @override
  String get watchRemove => 'Retirer';

  @override
  String get watchAddManual => 'Ajouter une adresse';

  @override
  String get watchAddr => 'Adresse (0x…)';

  @override
  String get watchAddrInvalid => 'Adresse hexadécimale invalide.';

  @override
  String get writeTitle => 'Écrire';

  @override
  String writeTarget(int count, String type) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count adresses',
      one: '1 adresse',
    );
    return '$_temp0 · $type';
  }

  @override
  String get writeNewValue => 'Nouvelle valeur';

  @override
  String get writeButton => 'Écrire';

  @override
  String writeDone(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count adresses écrites',
      one: '1 adresse écrite',
    );
    return '$_temp0';
  }

  @override
  String get writeExecTitle => 'Région exécutable';

  @override
  String get writeExecBody =>
      'Au moins une adresse se trouve dans une région de code exécutable. Y écrire peut faire planter le jeu. Écrire quand même ?';

  @override
  String get writeExecConfirm => 'Écrire quand même';

  @override
  String get writeGuardTitle => 'Écriture refusée';

  @override
  String writeGuardBody(String reasons) {
    return 'Le Deck a bloqué l\'écriture : $reasons.';
  }

  @override
  String get writeGuardConfirm =>
      'Je confirme qu\'il s\'agit d\'un jeu solo hors ligne.';

  @override
  String get writePartialTitle => 'Écriture partielle';

  @override
  String writePartialBody(int written, int requested) {
    return '$written sur $requested adresses écrites. Échecs :';
  }

  @override
  String get reasonEfault => 'adresse illisible';

  @override
  String get reasonGuard => 'bloquée par un garde-fou';

  @override
  String get reasonOutside => 'hors d\'une région inscriptible';

  @override
  String get settingsDeck => 'Deck appairé';

  @override
  String get settingsSecure => 'Chiffré (TLS, certificat épinglé)';

  @override
  String get settingsInsecure => 'Non chiffré';

  @override
  String settingsFingerprint(String fp) {
    return 'Empreinte : $fp';
  }

  @override
  String get settingsForget => 'Oublier ce Deck et ré-appairer';

  @override
  String get settingsForgetConfirm =>
      'Oublier ce Deck ? Il faudra scanner à nouveau son QR code.';

  @override
  String get settingsAbout => 'À propos';

  @override
  String get settingsAboutBody =>
      'Action ReDeck — logiciel libre sous licence GPL v3 ou ultérieure. Réservé aux jeux solo en local : aucune fonction anti-anti-cheat, aucun jeu en ligne.';

  @override
  String get navCheats => 'Cheats';

  @override
  String get cheatsTitle => 'Tables de cheats';

  @override
  String get cheatsNoGame => 'Lancez un jeu pour voir ses tables.';

  @override
  String get settingsArtCdn => 'Images depuis le CDN Steam';

  @override
  String get settingsArtCdnHint =>
      'Si le Deck n\'a pas l\'image du jeu, le téléphone la télécharge chez Valve (l\'AppID est alors transmis).';

  @override
  String get settingsPauseDefault => 'Pause pendant le scan par défaut';

  @override
  String get settingsLicenses => 'Licences';

  @override
  String get gameChipAnticheat => 'Anti-cheat';

  @override
  String get writeExecAck => 'Je comprends le risque';

  @override
  String guardBannerAllowed(String reasons) {
    return 'Anti-cheat détecté ($reasons) : écriture autorisée par le Deck, confirmation demandée à chaque fois. Réservé aux jeux solo hors ligne.';
  }

  @override
  String get resultsWatchSelected => 'Suivre';

  @override
  String get resultsLive => 'en direct';

  @override
  String watchAddedN(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count adresses ajoutées au suivi',
      one: '1 adresse ajoutée au suivi',
    );
    return '$_temp0';
  }

  @override
  String get pairSecureNote =>
      'Connexion chiffrée, certificat vérifié par empreinte.';

  @override
  String get errForbiddenNotGame =>
      'Ce processus n\'appartient pas au jeu détecté : le Deck refuse de s\'y attacher. Pour un jeu hors Steam, relancez le démon avec « redeck serve --allow-any-process ».';

  @override
  String get errForbiddenSteam =>
      'Le client Steam et son environnement d\'exécution sont toujours refusés (protection de votre session Steam).';

  @override
  String get errForbidden => 'Processus refusé par le Deck.';

  @override
  String get errStateChanged =>
      'La session a changé pendant la préparation du scan (autre appareil ?). État relu, vérifiez puis relancez.';

  @override
  String get errStorage =>
      'Pas assez de place sur le Deck pour ce scan. Libérez de l\'espace disque sur le Deck, ou commencez par une valeur exacte pour réduire le nombre de résultats.';

  @override
  String get errUndoUnavailable =>
      'Annulation impossible après un très gros scan : les résultats précédents n\'ont pas été conservés.';

  @override
  String get procNotAttachableGame => 'Hors du jeu détecté : attache refusée';

  @override
  String get onlineOnlyBanner =>
      'Jeu uniquement en ligne contre d\'autres joueurs : non pris en charge.';

  @override
  String get procNotAttachableOnline =>
      'Jeu en ligne contre d\'autres joueurs : toujours refusé';

  @override
  String get procNotAttachableSteam =>
      'Client Steam ou runtime : toujours refusé';

  @override
  String get allowAnyBanner =>
      'Le démon accepte n\'importe quel processus (--allow-any-process). Le client Steam reste refusé.';

  @override
  String get settingsAllowAny => 'Le démon accepte n\'importe quel processus';

  @override
  String get settingsAllowAnyHint =>
      'Option --allow-any-process active sur le Deck : l\'attache n\'est plus limitée au jeu détecté. Relancez « redeck serve » sans cette option pour revenir au mode sûr.';

  @override
  String get valErrTooLongText =>
      'Texte trop long (256 caractères et 1024 octets au plus).';

  @override
  String get valErrWildcardEdge =>
      'Le premier et le dernier octet ne peuvent pas être des jokers « ?? ».';

  @override
  String valErrLength(int size) {
    return 'La valeur doit faire exactement $size octets (longueur recherchée).';
  }

  @override
  String bytesCount(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count octets',
      one: '1 octet',
      zero: '0 octet',
    );
    return '$_temp0';
  }

  @override
  String bytesCountOf(int count, int size) {
    return '$count / $size octets';
  }

  @override
  String get typeText => 'texte';

  @override
  String get typeTextUtf8 => 'texte UTF-8';

  @override
  String get typeTextUtf16 => 'texte UTF-16';

  @override
  String get typeBytes => 'octets';

  @override
  String get scanText => 'Texte';

  @override
  String get scanIgnoreCase => 'Ignorer la casse';

  @override
  String get scanIgnoreCaseHint =>
      'Lettres ASCII seulement (A = a, mais É ≠ é).';

  @override
  String get scanBytesHint => 'ex. 48 8B 05';

  @override
  String get scanBytesHintWildcards =>
      'ex. 48 8B ?? ?? 05 (?? = n\'importe quel octet)';

  @override
  String get actionFreeze => 'Geler';

  @override
  String get actionUnfreeze => 'Dégeler';

  @override
  String get resultsFreezeSelected => 'Geler';

  @override
  String get freezeButton => 'Geler';

  @override
  String freezeDone(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs gelées',
      one: '1 valeur gelée',
    );
    return '$_temp0';
  }

  @override
  String freezeCleared(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs dégelées',
      one: '1 valeur dégelée',
      zero: 'Aucun gel actif',
    );
    return '$_temp0';
  }

  @override
  String get freezeClearAll => 'Tout dégeler';

  @override
  String freezeTooMany(int max) {
    return 'Trop de valeurs gelées : $max au plus.';
  }

  @override
  String freezeActive(String value) {
    return 'Gelée à $value';
  }

  @override
  String freezeAgain(String value) {
    return 'Regeler à $value';
  }

  @override
  String freezeFailing(String reason, int failures) {
    return 'Gel en échec : $reason ($failures/10)';
  }

  @override
  String get freezeExecBody =>
      'Au moins une adresse se trouve dans une région de code exécutable. La geler réécrit cette mémoire en continu et peut faire planter le jeu. Geler quand même ?';

  @override
  String get freezeExecConfirm => 'Geler quand même';

  @override
  String get freezeErrExec => 'région exécutable';

  @override
  String get freezeErrPermission => 'permission refusée';

  @override
  String get freezeRemovedFailures =>
      'Gel retiré : 10 écritures de suite ont échoué.';

  @override
  String get freezeRemovedProcessLost => 'Gels retirés : le jeu s\'est arrêté.';

  @override
  String get freezeRemovedDetached => 'Gels retirés : détaché du processus.';

  @override
  String get freezeRemovedGameChanged => 'Gels retirés : le jeu a changé.';

  @override
  String get freezeRemovedGuard => 'Gels retirés : anti-cheat détecté.';

  @override
  String get freezeRemovedShutdown =>
      'Gels retirés : Action ReDeck s\'est arrêté sur le Deck.';

  @override
  String get freezeRemovedOther => 'Gel retiré par le Deck.';

  @override
  String get writeFreeze => 'Geler cette valeur';

  @override
  String writeFreezeHint(int ms) {
    return 'Réécrite toutes les $ms ms jusqu\'au dégel.';
  }

  @override
  String get errFreezeRegion =>
      'Gel refusé : une adresse n\'est pas dans une région inscriptible.';

  @override
  String get errFreezeWildcard =>
      'Impossible de geler un motif contenant des jokers « ?? ».';

  @override
  String get watchSynced => 'Liste enregistrée sur le Deck';

  @override
  String get watchSyncing => 'Synchronisation avec le Deck…';

  @override
  String get watchSyncError => 'Non enregistrée sur le Deck (copie locale)';

  @override
  String get watchLocal => 'Copie locale sur ce téléphone';

  @override
  String get watchUnresolved => 'adresse non résolue';

  @override
  String watchUseSavedAddr(String addr) {
    return 'Utiliser $addr pour cette session';
  }

  @override
  String get settingsFreezeInterval => 'Fréquence du gel';

  @override
  String settingsFreezeIntervalValue(int ms) {
    return 'Toutes les $ms ms (s\'applique au prochain gel)';
  }

  @override
  String get settingsFreezeIntervalInvalid => 'Entre 50 et 5000 ms.';

  @override
  String get gameDetach => 'Détacher';

  @override
  String gameDetachConfirmTitle(String name) {
    return 'Se détacher de $name ?';
  }

  @override
  String gameDetachConfirmFreezes(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Les $count gels actifs seront retirés.',
      one: 'Le gel actif sera retiré.',
    );
    return '$_temp0';
  }

  @override
  String get gameDetachConfirmScan =>
      'Le scan en cours sera annulé (le jeu n\'est jamais laissé en pause).';

  @override
  String get gameDetachDone => 'Détaché. Le jeu continue normalement.';

  @override
  String get gameAttachedChip => 'Attaché';

  @override
  String get gameAttachedHint =>
      'Session active : scans, écriture et gel possibles.';

  @override
  String get gameNotAttachedHint =>
      'Choisissez le processus du jeu puis « Attacher ».';

  @override
  String get typeAll => 'Tous';

  @override
  String get typeHelpTitle => 'Types de valeur';

  @override
  String get typeHelpBody =>
      '« Tous » cherche la valeur dans tous les types numériques à la fois : chaque résultat indique ensuite son type réel. C\'est le bon choix quand on ne connaît pas le type.\n\nint8, int16, int32, int64 : entiers de 1, 2, 4 et 8 octets (int32 = entier 4 octets, le plus courant).\nuint8 … uint64 : mêmes tailles, sans signe. Pour une valeur positive, signé ou non signé ne change rien (mêmes octets) ; seuls les nombres négatifs ou très grands diffèrent.\n\nfloat32 (float) et float64 (double) : nombres à virgule de 4 et 8 octets (noms de Cheat Engine entre parenthèses).';

  @override
  String get scanAllNoUnknown =>
      'Valeur inconnue : choisissez un type précis (int32, float…) ; « Tous » ne la propose pas.';

  @override
  String get valErrAll => 'Nombre décimal attendu (ex. 8169 ou 12,5).';

  @override
  String get zeroTitle => 'Aucun résultat';

  @override
  String get zeroBody =>
      'Ce scan n\'a gardé aucune adresse. Pistes :\n• essayer le type « Tous » ou un autre type ;\n• vérifier que la valeur a bien changé dans le jeu avant de relancer le scan ;\n• repartir d\'une valeur inconnue, puis « augmentée » / « diminuée » : la valeur affichée peut différer de la valeur stockée, ou être protégée.';

  @override
  String get zeroNewAll => 'Nouveau scan en Tous';

  @override
  String get zeroUndo => 'Annuler (revenir)';

  @override
  String watchUnresolvedCount(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count entrées non résolues : leurs adresses viennent d\'une autre session du jeu.',
      one:
          '1 entrée non résolue : son adresse vient d\'une autre session du jeu.',
    );
    return '$_temp0';
  }

  @override
  String get watchUseAll => 'Utiliser toutes les adresses pour cette session';

  @override
  String get watchUseRiskTitle => 'Adresses d\'une autre session';

  @override
  String get watchUseRiskBody =>
      'Ces adresses ont été enregistrées pendant une autre session du jeu. Si le jeu a été relancé, elles peuvent désigner d\'autres données : la lecture est sans danger, mais écrire ou geler peut corrompre la partie ou faire planter le jeu. Vérifiez les valeurs lues avant toute écriture.';

  @override
  String watchUseAllConfirm(int count) {
    return 'Utiliser les $count adresses';
  }

  @override
  String get errSessionChanged =>
      'Le jeu a été relancé ou détaché entre-temps : ces adresses ne sont plus valables. Rien n\'a été envoyé.';

  @override
  String get errUnresolved =>
      'Cette valeur est introuvable pour le moment. Chargez une partie dans le jeu, puis réessayez.';

  @override
  String get cheatsUpdateTitle => 'Mise à jour nécessaire sur le Deck';

  @override
  String get cheatsUpdateBody =>
      'Mettez à jour Action ReDeck sur le Deck pour utiliser des tables de cheats ici.';

  @override
  String get cheatsNoTables =>
      'Aucune table pour ce jeu. Importez un fichier .CT (table Cheat Engine) enregistré sur ce téléphone.';

  @override
  String get cheatsImport => 'Importer une table .CT';

  @override
  String get cheatsImporting => 'Import en cours…';

  @override
  String cheatsImported(String name) {
    return 'Table « $name » importée';
  }

  @override
  String get cheatsLoadFailed => 'Impossible de lire les tables du Deck.';

  @override
  String get tableUnnamed => 'Table sans nom';

  @override
  String tableCountPatches(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count cheats à activer',
      one: '1 cheat à activer',
    );
    return '$_temp0';
  }

  @override
  String tableCountValues(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs',
      one: '1 valeur',
    );
    return '$_temp0';
  }

  @override
  String tableCountUnsupported(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count éléments non pris en charge',
      one: '1 élément non pris en charge',
    );
    return '$_temp0';
  }

  @override
  String get tableErrTooLarge =>
      'Ce fichier est trop gros pour une table de cheats.';

  @override
  String get tableErrUnreadable =>
      'Impossible de lire ce fichier. Copiez-le sur le téléphone, puis réessayez.';

  @override
  String get tableErrNoPicker =>
      'Ce téléphone n\'a pas de sélecteur de fichiers.';

  @override
  String get tableErrNotSaved =>
      'Le fichier n\'a pas pu être enregistré à cet endroit.';

  @override
  String get tableErrInvalid =>
      'Ce fichier n\'est pas une table Cheat Engine lisible. Choisissez un fichier .CT.';

  @override
  String tableErrTooMany(int max) {
    return 'Il y a déjà $max tables pour ce jeu, c\'est le maximum. Supprimez-en une d\'abord.';
  }

  @override
  String get tableErrGone =>
      'Cette table n\'est plus sur le Deck. Importez-la de nouveau dans l\'onglet Cheats.';

  @override
  String get tableErrGeneric =>
      'Le Deck n\'a pas pu faire cette action. Réessayez ; si le problème continue, redémarrez Action ReDeck sur le Deck.';

  @override
  String get tableErrScan =>
      'Une recherche est déjà en cours. Attendez qu\'elle se termine, puis réessayez.';

  @override
  String get tableErrNotAttached =>
      'Le jeu n\'est pas attaché. Allez dans l\'onglet Jeu, touchez « Attacher », puis réessayez.';

  @override
  String get tableErrProcessLost =>
      'Le jeu s\'est arrêté. Relancez-le, attachez-le dans l\'onglet Jeu, puis réessayez.';

  @override
  String get tableErrPermission =>
      'Le Deck refuse l\'accès à la mémoire du jeu. Redémarrez Action ReDeck sur le Deck, puis réessayez.';

  @override
  String get tableErrDelete =>
      'Un cheat actif n\'a pas pu être désactivé, la table est donc conservée. Fermez le jeu, puis supprimez-la.';

  @override
  String get tableDelete => 'Supprimer la table';

  @override
  String tableDeleteTitle(String name) {
    return 'Supprimer « $name » ?';
  }

  @override
  String get tableDeleteBody =>
      'Ses cheats actifs seront désactivés. Les valeurs déjà ajoutées au suivi restent.';

  @override
  String get tableDeleted => 'Table supprimée';

  @override
  String get tableExport => 'Enregistrer une copie (.CT)';

  @override
  String get tableExported => 'Fichier enregistré';

  @override
  String get tableTruncated =>
      'Cette table est très grande : seul le début est affiché.';

  @override
  String get tableAttachHint =>
      'Attachez le jeu (onglet Jeu) pour activer ces cheats et lire les valeurs.';

  @override
  String get tablePatchesHint =>
      'Mettez à jour Action ReDeck sur le Deck pour activer ces cheats.';

  @override
  String get tableNothingUsable =>
      'Rien dans cette table n\'est utilisable pour le moment.';

  @override
  String tableUnsupportedTitle(int count) {
    return 'Non pris en charge ($count)';
  }

  @override
  String get tableUnsupportedHint =>
      'Ces éléments ne sont jamais exécutés. Ils restent dans le fichier d\'origine.';

  @override
  String get tableUnsupportedLine => 'Ligne concernée dans la table';

  @override
  String get patchOn => 'Activé';

  @override
  String get patchOff => 'Désactivé';

  @override
  String get patchMismatch =>
      'Prévu pour une autre version du jeu : impossible à activer ici.';

  @override
  String get patchUnavailable => 'Indisponible : le jeu n\'est pas attaché.';

  @override
  String get patchNotFound =>
      'Indisponible : la partie du jeu à modifier n\'est pas chargée.';

  @override
  String patchEnabled(String name) {
    return '« $name » activé';
  }

  @override
  String patchDisabled(String name) {
    return '« $name » désactivé, le jeu est remis comme avant';
  }

  @override
  String patchConfirmTitle(String name) {
    return 'Activer « $name » ?';
  }

  @override
  String get patchConfirmBody =>
      'Ce cheat change le programme du jeu pendant qu\'il tourne, en mémoire seulement : les fichiers du jeu ne sont pas touchés.\n\n• Avant de changer quoi que ce soit, le Deck vérifie que le cheat correspond à votre version du jeu.\n• Le jeu est remis comme avant quand vous désactivez le cheat ou détachez le jeu.\n• Le jeu peut planter : sauvegardez votre partie d\'abord.\n\nCette question n\'est posée qu\'une fois par table. N\'utilisez que des tables dont vous connaissez l\'origine.';

  @override
  String get patchConfirmOk => 'Activer';

  @override
  String patchRefusedTitle(String name) {
    return '« $name » n\'a pas été activé';
  }

  @override
  String patchNotDisabledTitle(String name) {
    return '« $name » n\'a pas été désactivé';
  }

  @override
  String get patchErrMismatch =>
      'Cette table est faite pour une autre version du jeu. Rien n\'a été changé. Cherchez une table pour votre version.';

  @override
  String get patchErrMismatchOff =>
      'Le jeu ne contient plus ce que le cheat y avait mis, le Deck n\'y touche donc pas. Pour repartir de zéro, relancez le jeu.';

  @override
  String get patchErrNotFound =>
      'L\'endroit à modifier est introuvable dans le jeu. Soit la table est faite pour une autre version, soit cette partie du jeu n\'est pas encore chargée : entrez dans une partie, puis réessayez.';

  @override
  String get patchErrAmbiguous =>
      'Plusieurs endroits du jeu correspondent à ce cheat. Impossible de savoir lequel est le bon, rien n\'a donc été changé.';

  @override
  String get patchRestoreFailed =>
      'Un cheat n\'a pas pu être désactivé proprement : le jeu reste modifié. Relancez le jeu pour revenir à la normale.';

  @override
  String get valueNotLocatable =>
      'Position inconnue : dépend d\'un script non pris en charge.';

  @override
  String get valueSearchable => 'Position à retrouver';

  @override
  String get valueWatched => 'Dans le suivi';

  @override
  String valueAddAll(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Ajouter les $count valeurs au suivi',
      one: 'Ajouter la valeur au suivi',
    );
    return '$_temp0';
  }

  @override
  String valuesAdded(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs ajoutées au suivi',
      one: '1 valeur ajoutée au suivi',
    );
    return '$_temp0';
  }

  @override
  String valuesSkipped(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Suivi plein : $count valeurs n\'ont pas été ajoutées.',
      one: 'Suivi plein : 1 valeur n\'a pas été ajoutée.',
    );
    return '$_temp0';
  }

  @override
  String valuesRestored(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs retrouvées',
      one: '1 valeur retrouvée',
    );
    return '$_temp0';
  }

  @override
  String get locateTitle => 'Retrouver les valeurs';

  @override
  String locateCardBody(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count valeurs de cette table changent de place à chaque partie. Donnez-en une seule, visible à l\'écran, pour les retrouver toutes.',
      one:
          '1 valeur de cette table change de place à chaque partie. Donnez sa valeur actuelle pour la retrouver.',
    );
    return '$_temp0';
  }

  @override
  String get locateCardDone => 'Ces valeurs sont dans votre suivi.';

  @override
  String get locateSeeWatch => 'Voir le suivi';

  @override
  String get locateAgain => 'Retrouver à nouveau';

  @override
  String get locateIntro =>
      'Choisissez une valeur que vous voyez en ce moment dans le jeu (par exemple l\'or), puis tapez le nombre affiché.';

  @override
  String get locateWhich => 'Quelle valeur voyez-vous ?';

  @override
  String get locateNumber => 'Nombre affiché dans le jeu';

  @override
  String get locatePick => 'Choisissez une valeur.';

  @override
  String get locateTwice => 'Cette valeur est déjà choisie.';

  @override
  String get locateAddKnown => 'Ajouter une autre valeur visible';

  @override
  String get locateRemoveKnown => 'Retirer cette ligne';

  @override
  String get locateSearch => 'Chercher';

  @override
  String get locateSearching =>
      'Recherche dans la mémoire du jeu… (30 secondes au plus)';

  @override
  String get locateNone =>
      'Rien trouvé. Vérifiez que le nombre est toujours le même dans le jeu, tapez-le sans espace ni séparateur de milliers, ou essayez une autre valeur.';

  @override
  String get locateOne =>
      'Trouvé ! Vérifiez que ces nombres sont bien ceux du jeu.';

  @override
  String get locateChosen => 'Vérifiez que ces nombres sont bien ceux du jeu.';

  @override
  String get locateMany =>
      'Plusieurs endroits correspondent. Ajoutez une deuxième valeur visible dans le jeu pour trouver le bon.';

  @override
  String get locateManyPick =>
      'Ou choisissez la liste qui ressemble à votre partie :';

  @override
  String get locateManyMore => 'Il y en a d\'autres, non affichées.';

  @override
  String locateCandidate(int n) {
    return 'Possibilité $n';
  }

  @override
  String get locateBack => 'Voir les autres possibilités';

  @override
  String locateUse(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Utiliser ces $count valeurs',
      one: 'Utiliser cette valeur',
    );
    return '$_temp0';
  }

  @override
  String get locateErrTimeout =>
      'La recherche a pris trop de temps. Ajoutez une deuxième valeur, ou réessayez dans un endroit calme du jeu.';

  @override
  String get locateErrRefused =>
      'Le Deck ne peut pas chercher avec ces valeurs. Vérifiez les nombres tapés ou choisissez une autre valeur.';

  @override
  String get stalePrevious => 'Partie précédente';

  @override
  String staleBanner(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'Le jeu a été relancé : $count valeurs ont changé de place. Elles ne sont ni lues ni modifiées tant qu\'elles ne sont pas retrouvées.',
      one:
          'Le jeu a été relancé : 1 valeur a changé de place. Elle n\'est ni lue ni modifiée tant qu\'elle n\'est pas retrouvée.',
    );
    return '$_temp0';
  }

  @override
  String get staleFind => 'Retrouver';

  @override
  String staleNoSource(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count valeurs ne viennent pas d\'une table : cherchez-les de nouveau avec un scan, ou importez leur table dans l\'onglet Cheats.',
      one:
          '1 valeur ne vient pas d\'une table : cherchez-la de nouveau avec un scan, ou importez sa table dans l\'onglet Cheats.',
    );
    return '$_temp0';
  }

  @override
  String staleRemove(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Retirer ces $count valeurs',
      one: 'Retirer cette valeur',
    );
    return '$_temp0';
  }

  @override
  String staleRemoveConfirm(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Retirer $count valeurs du suivi ?',
      one: 'Retirer 1 valeur du suivi ?',
    );
    return '$_temp0';
  }

  @override
  String get staleExplain =>
      'Cette valeur a été trouvée avant le dernier démarrage du jeu. Elle a changé de place depuis : l\'ancienne adresse n\'est donc plus utilisée.';

  @override
  String get watchExport => 'Enregistrer le suivi en .CT';

  @override
  String get reasonCtInjection =>
      'Ajoute du nouveau code au jeu d\'une façon que le Deck ne sait pas reproduire.';

  @override
  String get reasonCtLua => 'Script Lua : jamais exécuté.';

  @override
  String get reasonCtAsm =>
      'Contient des instructions que le Deck ne sait pas traduire.';

  @override
  String get reasonCtSymbol =>
      'Dépend d\'un repère que cette table ne définit pas.';

  @override
  String get reasonCtNoOriginal =>
      'Ne dit pas comment remettre le jeu comme avant : il serait impossible de le désactiver.';

  @override
  String get reasonCtType =>
      'Type de valeur propre à Cheat Engine, pas encore pris en charge.';

  @override
  String get reasonCtSyntax =>
      'Écrit d\'une façon que le Deck ne comprend pas.';

  @override
  String get reasonCtTooLarge => 'Trop grand pour être utilisé sans risque.';

  @override
  String get reasonCtForms => 'Fenêtres de Cheat Engine : sans objet ici.';

  @override
  String get reasonCtStructures =>
      'Descriptions de structures pour Cheat Engine : non utilisées.';

  @override
  String get reasonCtFiles => 'Fichiers joints à la table : jamais ouverts.';

  @override
  String get reasonCtSymbols =>
      'Repères enregistrés à part dans la table : non utilisés.';

  @override
  String get reasonCtCodeList => 'Liste d\'extraits de code : non utilisée.';

  @override
  String get reasonCtUnknown =>
      'Élément inconnu d\'Action ReDeck : laissé de côté.';

  @override
  String get patchNotChecked => 'Vérification en cours…';

  @override
  String get patchPattern =>
      'Introuvable dans le jeu : autre version, ou partie pas encore chargée.';

  @override
  String get patchAmbiguous =>
      'Indisponible : plusieurs endroits du jeu correspondent.';

  @override
  String patchErrOverlap(String name) {
    return 'Ce cheat change la même partie du jeu que « $name », qui est activé. Désactivez d\'abord « $name ».';
  }

  @override
  String get patchErrOverlapOther =>
      'Un autre cheat déjà activé change la même partie du jeu. Désactivez-le d\'abord.';

  @override
  String get patchErrShared =>
      'Cette partie du jeu ne peut pas être changée sans risque. Rien n\'a été fait.';

  @override
  String get patchErrTimeout =>
      'Le Deck a mis trop de temps à trouver l\'endroit à modifier. Réessayez à un moment calme du jeu.';

  @override
  String patchOffConfirmTitle(String name) {
    return 'Désactiver « $name » ?';
  }

  @override
  String get patchOffConfirmBody =>
      'Ce cheat était déjà en place quand Action ReDeck a démarré sur le Deck. Le désactiver remet le programme du jeu comme avant, pendant qu\'il tourne. Sauvegardez votre partie d\'abord : le jeu peut planter.';

  @override
  String get patchOffConfirmOk => 'Désactiver';

  @override
  String detachRestoreFailed(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'Détaché, mais $count cheats n\'ont pas pu être retirés : ils restent actifs. Relancez le jeu pour les effacer.',
      one:
          'Détaché, mais 1 cheat n\'a pas pu être retiré : il reste actif. Relancez le jeu pour l\'effacer.',
    );
    return '$_temp0';
  }

  @override
  String get locateErrBusy =>
      'Le Deck cherche déjà des valeurs, peut-être pour un autre appareil. Attendez quelques secondes, puis réessayez.';

  @override
  String get keepAction => 'Garder après un redémarrage';

  @override
  String get keepExplain =>
      'Le jeu range ces valeurs ailleurs à chaque démarrage. En comparant deux démarrages, le Deck peut apprendre à les retrouver seul : vous devrez relancer le jeu une fois.';

  @override
  String keepMax(int max) {
    return '$max valeurs au plus à la fois.';
  }

  @override
  String keepStart(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Garder ces $count valeurs',
      one: 'Garder cette valeur',
      zero: 'Choisissez une valeur',
    );
    return '$_temp0';
  }

  @override
  String keepOffer(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: '$count valeurs seront à retrouver au prochain démarrage du jeu.',
      one: '1 valeur sera à retrouver au prochain démarrage du jeu.',
    );
    return '$_temp0';
  }

  @override
  String get keepRunning => 'Étape 1 sur 2 : recherche…';

  @override
  String get keepRunningBody =>
      'Une minute au plus. Restez à un moment calme du jeu, sans charger de partie.';

  @override
  String get keepStep1Title => 'Première étape réussie';

  @override
  String get keepRestartBody =>
      'Sauvegardez votre partie, relancez le jeu, puis revenez ici : la fin se fait en une minute.';

  @override
  String get keepWaitTitle => '1 redémarrage à faire';

  @override
  String get keepWaitDone => 'J\'ai relancé le jeu';

  @override
  String get keepFindTitle => 'Étape 2 sur 2';

  @override
  String get keepFindBody =>
      'Le jeu a été relancé. Chargez votre partie, puis tapez un nombre visible dans le jeu.';

  @override
  String get keepFindByHand =>
      'Le jeu a été relancé. Chargez votre partie, puis retrouvez ces valeurs avec un scan.';

  @override
  String get keepFindGo => 'Retrouver et terminer';

  @override
  String get keepVerifyBody =>
      'Les valeurs sont retrouvées. Il ne reste qu\'à terminer.';

  @override
  String get keepFinish => 'Terminer';

  @override
  String get keepDoneTitle => 'Adresse permanente trouvée';

  @override
  String keepDoneBody(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          '$count valeurs s\'afficheront désormais toutes seules à chaque partie.',
      one: '1 valeur s\'affichera désormais toute seule à chaque partie.',
    );
    return '$_temp0';
  }

  @override
  String get keepNoneTitle => 'Rien trouvé cette fois';

  @override
  String keepNoneBody(String names) {
    return 'Le Deck n\'a pas trouvé d\'adresse permanente pour : $names. Votre suivi n\'a pas changé. Un nouvel essai, avec plusieurs valeurs à la fois, peut réussir.';
  }

  @override
  String keepNoneFor(String names) {
    return 'Pas d\'adresse permanente trouvée pour : $names. Ces valeurs restent comme avant.';
  }

  @override
  String get keepNotSaved =>
      'Pas encore enregistré sur le Deck. Vérifiez la connexion, puis touchez « Réessayer » dans le Suivi.';

  @override
  String get keepPartialTitle => 'Il manque des valeurs';

  @override
  String keepPartialBody(String names) {
    return 'Pas encore retrouvées : $names. Si vous terminez sans elles, il faudra un autre redémarrage du jeu pour les garder.';
  }

  @override
  String get keepPartialLater => 'Les chercher d\'abord';

  @override
  String get keepPartialOk => 'Terminer sans elles';

  @override
  String get keepScanTitle => 'À retrouver avec un scan';

  @override
  String get keepScanBody =>
      'Cherchez chaque valeur dans l\'onglet Scan avec le type indiqué. Dans les résultats, touchez la bonne ligne, puis « C\'est … ».';

  @override
  String get keepScanGo => 'Aller au scan';

  @override
  String keepThisIs(String name) {
    return 'C\'est « $name »';
  }

  @override
  String keepFoundOne(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Retrouvée. Il en reste $count.',
      one: 'Retrouvée. Il en reste 1.',
    );
    return '$_temp0';
  }

  @override
  String get keepAbandon => 'Abandonner';

  @override
  String get keepAbandonBody =>
      'Abandonner ? Les valeurs restent dans le suivi, mais elles seront à retrouver à chaque démarrage du jeu.';

  @override
  String get keepLost =>
      'Introuvable pour le moment. Chargez votre partie. Si rien ne change, le jeu a peut-être été mis à jour.';

  @override
  String get keepSameTitle => 'Le jeu n\'a pas encore été relancé';

  @override
  String get keepSameProcess =>
      'Quittez complètement le jeu, lancez-le de nouveau, puis revenez ici.';

  @override
  String get keepNoGameTitle => 'Aucun jeu lancé';

  @override
  String get keepNoGameBody =>
      'Lancez le jeu sur le Deck et chargez votre partie, puis réessayez.';

  @override
  String get keepErrTitle => 'La recherche s\'est arrêtée';

  @override
  String get keepErrFailed =>
      'Le Deck n\'a pas pu terminer. Rien n\'a changé dans votre suivi : réessayez à un moment calme du jeu.';

  @override
  String get keepErrTimeout =>
      'Le Deck a mis trop de temps. Rien n\'a changé dans votre suivi : réessayez à un moment calme du jeu, ou avec moins de valeurs.';

  @override
  String get keepErrGone =>
      'Cette recherche n\'est plus sur le Deck. Recommencez avec « Garder après un redémarrage ».';

  @override
  String get keepErrNoPath =>
      'Aucune valeur n\'est à la place attendue. Rien n\'a changé dans votre suivi, et la recherche est gardée. Vérifiez les valeurs du suivi : si elles sont fausses, touchez « Retrouver », puis recommencez. Si elles sont justes, abandonnez cette recherche et refaites-en une.';

  @override
  String get keepErrChanged =>
      'Le jeu a redémarré entre-temps. Rien n\'a changé dans votre suivi : recommencez.';

  @override
  String get freezeErrUnresolved => 'introuvable pour le moment';

  @override
  String get makeAction => 'Créer un cheat';

  @override
  String get makeTitle => 'Créer un cheat';

  @override
  String get makeTable => 'Mes cheats';

  @override
  String get makeHint =>
      'Pas de table pour ce jeu ? Créez vos propres cheats : cherchez une valeur, touchez-la dans les résultats, puis « Créer un cheat ».';

  @override
  String makePlay(String name) {
    return 'Retournez au jeu et faites changer « $name » : perdez-en, gagnez-en. Ce qui la modifie s\'affichera ici. Rien n\'est changé dans le jeu pour l\'instant.';
  }

  @override
  String get makeChoose =>
      'Voici ce qui modifie cette valeur dans le jeu. Touchez celui que vous voulez changer. Vous pouvez continuer à jouer pour en trouver d\'autres.';

  @override
  String get makeUp => 'Fait monter la valeur';

  @override
  String get makeDown => 'Fait baisser la valeur';

  @override
  String get makeBoth => 'Fait monter et baisser la valeur';

  @override
  String get makeSame => 'Réécrit la valeur sans la changer';

  @override
  String makeHits(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Vu $count fois',
      one: 'Vu une fois',
    );
    return '$_temp0';
  }

  @override
  String get makeAlone => 'Ne touche que cette valeur';

  @override
  String makeShared(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other: 'Modifie aussi $count autres valeurs',
      one: 'Modifie aussi une autre valeur',
    );
    return '$_temp0';
  }

  @override
  String makeSharedHelp(int count) {
    String _temp0 = intl.Intl.pluralLogic(
      count,
      locale: localeName,
      other:
          'Attention : le jeu s\'en sert aussi pour $count autres valeurs, peut-être celles des ennemis. Le cheat agira sur toutes.',
      one:
          'Attention : le jeu s\'en sert aussi pour une autre valeur, peut-être celle d\'un ennemi. Le cheat agira sur les deux.',
    );
    return '$_temp0';
  }

  @override
  String get makeOwn =>
      'C\'est un de vos cheats actifs : désactivez-le pour en créer un autre ici';

  @override
  String get makeUnusable => 'Impossible d\'en faire un cheat';

  @override
  String get makeEnded =>
      'La surveillance est terminée. Vous pouvez encore choisir ci-dessous.';

  @override
  String get makeTooFrequent =>
      'Le jeu réécrit cette valeur sans arrêt : la surveillance s\'est arrêtée pour ne pas le ralentir.';

  @override
  String get makeAgain => 'Surveiller de nouveau';

  @override
  String get makeWhat => 'Que doit faire le cheat ?';

  @override
  String get effectNoDecrease => 'Ne baisse plus';

  @override
  String get effectNoDecreaseHelp =>
      'Les gains passent, les pertes sont annulées. Idéal pour la vie ou l\'argent.';

  @override
  String get effectNoIncrease => 'Ne monte plus';

  @override
  String get effectNoIncreaseHelp =>
      'Les baisses passent, les hausses sont annulées. Pour un temps d\'attente ou une alerte.';

  @override
  String get effectBlock => 'Ne change plus';

  @override
  String get effectBlockHelp =>
      'Cette partie du jeu ne modifie plus rien, ni en plus ni en moins.';

  @override
  String get effectMultiply => 'Gains multipliés';

  @override
  String get effectMultiplyHelp =>
      'Ce que vous gagnez est multiplié, les pertes restent normales.';

  @override
  String get effectSet => 'Valeur fixe';

  @override
  String get effectSetHelp =>
      'À chaque changement, le jeu met toujours cette valeur.';

  @override
  String get effectFactor => 'Multiplier par';

  @override
  String get effectFactorHelp => 'De 2 à 1000';

  @override
  String get effectValue => 'Valeur';

  @override
  String get makeName => 'Nom du cheat';

  @override
  String get makeCreate => 'Créer ce cheat';

  @override
  String makeDone(String name) {
    return '« $name » est créé. Activez-le quand vous voulez.';
  }

  @override
  String get makeRefused => 'Ce cheat n\'a pas été créé';

  @override
  String makeUnfreeze(String name) {
    return '« $name » est figée : le jeu ne peut pas la faire changer. Il faut la libérer d\'abord.';
  }

  @override
  String makeDelete(String name) {
    return 'Supprimer le cheat « $name » ? S\'il est actif, le jeu est remis comme avant.';
  }

  @override
  String makeAll(int count) {
    return 'Un cheat pour chacune des $count valeurs';
  }

  @override
  String get makeAllHelp =>
      'Utile quand elles changent ensemble et que vous ne savez pas laquelle compte.';

  @override
  String makeStep(int index, int count) {
    return 'Valeur $index sur $count';
  }

  @override
  String get makeSkip => 'Passer';

  @override
  String get makeFinish => 'Terminer';
}
