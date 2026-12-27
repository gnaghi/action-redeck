import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:intl/intl.dart' as intl;

import 'app_localizations_en.dart';
import 'app_localizations_fr.dart';

// ignore_for_file: type=lint

/// Callers can lookup localized strings with an instance of AppLocalizations
/// returned by `AppLocalizations.of(context)`.
///
/// Applications need to include `AppLocalizations.delegate()` in their app's
/// `localizationDelegates` list, and the locales they support in the app's
/// `supportedLocales` list. For example:
///
/// ```dart
/// import 'l10n/app_localizations.dart';
///
/// return MaterialApp(
///   localizationsDelegates: AppLocalizations.localizationsDelegates,
///   supportedLocales: AppLocalizations.supportedLocales,
///   home: MyApplicationHome(),
/// );
/// ```
///
/// ## Update pubspec.yaml
///
/// Please make sure to update your pubspec.yaml to include the following
/// packages:
///
/// ```yaml
/// dependencies:
///   # Internationalization support.
///   flutter_localizations:
///     sdk: flutter
///   intl: any # Use the pinned version from flutter_localizations
///
///   # Rest of dependencies
/// ```
///
/// ## iOS Applications
///
/// iOS applications define key application metadata, including supported
/// locales, in an Info.plist file that is built into the application bundle.
/// To configure the locales supported by your app, you’ll need to edit this
/// file.
///
/// First, open your project’s ios/Runner.xcworkspace Xcode workspace file.
/// Then, in the Project Navigator, open the Info.plist file under the Runner
/// project’s Runner folder.
///
/// Next, select the Information Property List item, select Add Item from the
/// Editor menu, then select Localizations from the pop-up menu.
///
/// Select and expand the newly-created Localizations item then, for each
/// locale your application supports, add a new item and select the locale
/// you wish to add from the pop-up menu in the Value field. This list should
/// be consistent with the languages listed in the AppLocalizations.supportedLocales
/// property.
abstract class AppLocalizations {
  AppLocalizations(String locale)
    : localeName = intl.Intl.canonicalizedLocale(locale.toString());

  final String localeName;

  static AppLocalizations of(BuildContext context) {
    return Localizations.of<AppLocalizations>(context, AppLocalizations)!;
  }

  static const LocalizationsDelegate<AppLocalizations> delegate =
      _AppLocalizationsDelegate();

  /// A list of this localizations delegate along with the default localizations
  /// delegates.
  ///
  /// Returns a list of localizations delegates containing this delegate along with
  /// GlobalMaterialLocalizations.delegate, GlobalCupertinoLocalizations.delegate,
  /// and GlobalWidgetsLocalizations.delegate.
  ///
  /// Additional delegates can be added by appending to this list in
  /// MaterialApp. This list does not have to be used at all if a custom list
  /// of delegates is preferred or required.
  static const List<LocalizationsDelegate<dynamic>> localizationsDelegates =
      <LocalizationsDelegate<dynamic>>[
        delegate,
        GlobalMaterialLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
      ];

  /// A list of this localizations delegate's supported locales.
  static const List<Locale> supportedLocales = <Locale>[
    Locale('fr'),
    Locale('en'),
  ];

  /// No description provided for @appTitle.
  ///
  /// In fr, this message translates to:
  /// **'Action ReDeck'**
  String get appTitle;

  /// No description provided for @navGame.
  ///
  /// In fr, this message translates to:
  /// **'Jeu'**
  String get navGame;

  /// No description provided for @navScan.
  ///
  /// In fr, this message translates to:
  /// **'Scan'**
  String get navScan;

  /// No description provided for @navResults.
  ///
  /// In fr, this message translates to:
  /// **'Résultats'**
  String get navResults;

  /// No description provided for @navWatch.
  ///
  /// In fr, this message translates to:
  /// **'Suivi'**
  String get navWatch;

  /// No description provided for @settings.
  ///
  /// In fr, this message translates to:
  /// **'Réglages'**
  String get settings;

  /// No description provided for @cancel.
  ///
  /// In fr, this message translates to:
  /// **'Annuler'**
  String get cancel;

  /// No description provided for @ok.
  ///
  /// In fr, this message translates to:
  /// **'OK'**
  String get ok;

  /// No description provided for @retry.
  ///
  /// In fr, this message translates to:
  /// **'Réessayer'**
  String get retry;

  /// No description provided for @close.
  ///
  /// In fr, this message translates to:
  /// **'Fermer'**
  String get close;

  /// No description provided for @save.
  ///
  /// In fr, this message translates to:
  /// **'Enregistrer'**
  String get save;

  /// No description provided for @refresh.
  ///
  /// In fr, this message translates to:
  /// **'Rafraîchir'**
  String get refresh;

  /// No description provided for @connOnline.
  ///
  /// In fr, this message translates to:
  /// **'Connecté'**
  String get connOnline;

  /// No description provided for @connConnecting.
  ///
  /// In fr, this message translates to:
  /// **'Connexion…'**
  String get connConnecting;

  /// No description provided for @connOffline.
  ///
  /// In fr, this message translates to:
  /// **'Hors ligne, nouvelle tentative…'**
  String get connOffline;

  /// No description provided for @connUnauthorized.
  ///
  /// In fr, this message translates to:
  /// **'Jeton refusé : ré-appairez le Deck'**
  String get connUnauthorized;

  /// No description provided for @connIdle.
  ///
  /// In fr, this message translates to:
  /// **'Non connecté'**
  String get connIdle;

  /// No description provided for @insecureBanner.
  ///
  /// In fr, this message translates to:
  /// **'Connexion non chiffrée (mode débogage --insecure-http)'**
  String get insecureBanner;

  /// No description provided for @pairTitle.
  ///
  /// In fr, this message translates to:
  /// **'Appairer un Steam Deck'**
  String get pairTitle;

  /// No description provided for @pairIntro.
  ///
  /// In fr, this message translates to:
  /// **'Sur le Deck, lancez « redeck serve » puis scannez le QR code affiché, ou collez l\'URL redeck://pair… affichée sous le QR.'**
  String get pairIntro;

  /// No description provided for @pairScan.
  ///
  /// In fr, this message translates to:
  /// **'Scanner le QR code'**
  String get pairScan;

  /// No description provided for @pairPasteLabel.
  ///
  /// In fr, this message translates to:
  /// **'URL d\'appairage'**
  String get pairPasteLabel;

  /// No description provided for @pairPaste.
  ///
  /// In fr, this message translates to:
  /// **'Coller'**
  String get pairPaste;

  /// No description provided for @pairButton.
  ///
  /// In fr, this message translates to:
  /// **'Appairer'**
  String get pairButton;

  /// No description provided for @pairChecking.
  ///
  /// In fr, this message translates to:
  /// **'Vérification de la connexion…'**
  String get pairChecking;

  /// No description provided for @pairInsecureTitle.
  ///
  /// In fr, this message translates to:
  /// **'Connexion non chiffrée'**
  String get pairInsecureTitle;

  /// No description provided for @pairInsecureBody.
  ///
  /// In fr, this message translates to:
  /// **'Ce Deck a été lancé avec --insecure-http : le jeton et les données circuleront en clair sur le Wi-Fi. À réserver au débogage sur un réseau de confiance.'**
  String get pairInsecureBody;

  /// No description provided for @pairInsecureAccept.
  ///
  /// In fr, this message translates to:
  /// **'Continuer sans chiffrement'**
  String get pairInsecureAccept;

  /// No description provided for @pairErrNotRedeck.
  ///
  /// In fr, this message translates to:
  /// **'Ce n\'est pas une URL d\'appairage redeck://pair.'**
  String get pairErrNotRedeck;

  /// No description provided for @pairErrVersion.
  ///
  /// In fr, this message translates to:
  /// **'Version d\'appairage non prise en charge : mettez l\'application à jour.'**
  String get pairErrVersion;

  /// No description provided for @pairErrHost.
  ///
  /// In fr, this message translates to:
  /// **'Adresse IP du Deck invalide.'**
  String get pairErrHost;

  /// No description provided for @pairErrPort.
  ///
  /// In fr, this message translates to:
  /// **'Port invalide.'**
  String get pairErrPort;

  /// No description provided for @pairErrToken.
  ///
  /// In fr, this message translates to:
  /// **'Jeton invalide.'**
  String get pairErrToken;

  /// No description provided for @pairErrFingerprint.
  ///
  /// In fr, this message translates to:
  /// **'Empreinte du certificat invalide.'**
  String get pairErrFingerprint;

  /// No description provided for @pairErrMissingFp.
  ///
  /// In fr, this message translates to:
  /// **'Empreinte du certificat absente.'**
  String get pairErrMissingFp;

  /// No description provided for @pairErrScheme.
  ///
  /// In fr, this message translates to:
  /// **'Paramètres de sécurité incohérents.'**
  String get pairErrScheme;

  /// No description provided for @scannerTitle.
  ///
  /// In fr, this message translates to:
  /// **'Scanner le QR du Deck'**
  String get scannerTitle;

  /// No description provided for @scannerHint.
  ///
  /// In fr, this message translates to:
  /// **'Visez le QR code affiché par « redeck serve ».'**
  String get scannerHint;

  /// No description provided for @scannerNotRedeck.
  ///
  /// In fr, this message translates to:
  /// **'QR code non reconnu'**
  String get scannerNotRedeck;

  /// No description provided for @errNetwork.
  ///
  /// In fr, this message translates to:
  /// **'Deck injoignable. Vérifiez le Wi-Fi et que « redeck serve » tourne.'**
  String get errNetwork;

  /// No description provided for @errTimeout.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck ne répond pas (délai dépassé).'**
  String get errTimeout;

  /// No description provided for @errPinMismatch.
  ///
  /// In fr, this message translates to:
  /// **'Le certificat du Deck ne correspond pas à l\'empreinte appairée. Ré-appairez si le Deck a été réinstallé ; sinon, quelqu\'un s\'interpose peut-être.'**
  String get errPinMismatch;

  /// No description provided for @errTls.
  ///
  /// In fr, this message translates to:
  /// **'Échec de la connexion sécurisée.'**
  String get errTls;

  /// No description provided for @errBadResponse.
  ///
  /// In fr, this message translates to:
  /// **'Réponse inattendue du Deck.'**
  String get errBadResponse;

  /// No description provided for @errUnauthorized.
  ///
  /// In fr, this message translates to:
  /// **'Jeton refusé : ré-appairez le Deck.'**
  String get errUnauthorized;

  /// No description provided for @errGeneric.
  ///
  /// In fr, this message translates to:
  /// **'Erreur ({code})'**
  String errGeneric(String code);

  /// No description provided for @gameNone.
  ///
  /// In fr, this message translates to:
  /// **'Aucun jeu détecté'**
  String get gameNone;

  /// No description provided for @gameNoneHint.
  ///
  /// In fr, this message translates to:
  /// **'Lancez un jeu solo sur le Deck, ou choisissez un processus ci-dessous.'**
  String get gameNoneHint;

  /// No description provided for @gameAppId.
  ///
  /// In fr, this message translates to:
  /// **'AppID {id}'**
  String gameAppId(String id);

  /// No description provided for @gameSource.
  ///
  /// In fr, this message translates to:
  /// **'Détection : {source}'**
  String gameSource(String source);

  /// No description provided for @gameProcesses.
  ///
  /// In fr, this message translates to:
  /// **'Processus candidats'**
  String get gameProcesses;

  /// No description provided for @gameNoProcesses.
  ///
  /// In fr, this message translates to:
  /// **'Aucun processus candidat.'**
  String get gameNoProcesses;

  /// No description provided for @gameShowAll.
  ///
  /// In fr, this message translates to:
  /// **'Afficher tous mes processus'**
  String get gameShowAll;

  /// No description provided for @gameRecommended.
  ///
  /// In fr, this message translates to:
  /// **'Recommandé'**
  String get gameRecommended;

  /// No description provided for @gameScore.
  ///
  /// In fr, this message translates to:
  /// **'score {score}'**
  String gameScore(int score);

  /// No description provided for @gameAttach.
  ///
  /// In fr, this message translates to:
  /// **'Attacher à {name} ({pid})'**
  String gameAttach(String name, int pid);

  /// No description provided for @gameAttached.
  ///
  /// In fr, this message translates to:
  /// **'Attaché à {name} (PID {pid})'**
  String gameAttached(String name, int pid);

  /// No description provided for @gameNotAttached.
  ///
  /// In fr, this message translates to:
  /// **'Aucun processus attaché'**
  String get gameNotAttached;

  /// No description provided for @gameAttachDone.
  ///
  /// In fr, this message translates to:
  /// **'Attaché. Les résultats précédents ont été effacés.'**
  String get gameAttachDone;

  /// No description provided for @guardBanner.
  ///
  /// In fr, this message translates to:
  /// **'Anti-cheat détecté ({reasons}) : écriture bloquée par le Deck. Réservé aux jeux solo hors ligne.'**
  String guardBanner(String reasons);

  /// No description provided for @needAttach.
  ///
  /// In fr, this message translates to:
  /// **'Attachez d\'abord un processus dans l\'onglet Jeu.'**
  String get needAttach;

  /// No description provided for @goToGame.
  ///
  /// In fr, this message translates to:
  /// **'Aller à Jeu'**
  String get goToGame;

  /// No description provided for @newScanTitle.
  ///
  /// In fr, this message translates to:
  /// **'Nouveau scan'**
  String get newScanTitle;

  /// No description provided for @nextScanTitle.
  ///
  /// In fr, this message translates to:
  /// **'Scan suivant'**
  String get nextScanTitle;

  /// No description provided for @scanType.
  ///
  /// In fr, this message translates to:
  /// **'Type de valeur'**
  String get scanType;

  /// No description provided for @scanComparison.
  ///
  /// In fr, this message translates to:
  /// **'Comparaison'**
  String get scanComparison;

  /// No description provided for @cmpExact.
  ///
  /// In fr, this message translates to:
  /// **'Valeur exacte'**
  String get cmpExact;

  /// No description provided for @cmpBetween.
  ///
  /// In fr, this message translates to:
  /// **'Entre'**
  String get cmpBetween;

  /// No description provided for @cmpUnknown.
  ///
  /// In fr, this message translates to:
  /// **'Valeur inconnue'**
  String get cmpUnknown;

  /// No description provided for @modeExact.
  ///
  /// In fr, this message translates to:
  /// **'Égal à'**
  String get modeExact;

  /// No description provided for @modeChanged.
  ///
  /// In fr, this message translates to:
  /// **'Modifiée'**
  String get modeChanged;

  /// No description provided for @modeUnchanged.
  ///
  /// In fr, this message translates to:
  /// **'Inchangée'**
  String get modeUnchanged;

  /// No description provided for @modeIncreased.
  ///
  /// In fr, this message translates to:
  /// **'Augmentée'**
  String get modeIncreased;

  /// No description provided for @modeDecreased.
  ///
  /// In fr, this message translates to:
  /// **'Diminuée'**
  String get modeDecreased;

  /// No description provided for @modeBetween.
  ///
  /// In fr, this message translates to:
  /// **'Entre'**
  String get modeBetween;

  /// No description provided for @modeIncreasedBy.
  ///
  /// In fr, this message translates to:
  /// **'Augmentée de'**
  String get modeIncreasedBy;

  /// No description provided for @modeDecreasedBy.
  ///
  /// In fr, this message translates to:
  /// **'Diminuée de'**
  String get modeDecreasedBy;

  /// No description provided for @scanValue.
  ///
  /// In fr, this message translates to:
  /// **'Valeur'**
  String get scanValue;

  /// No description provided for @scanMin.
  ///
  /// In fr, this message translates to:
  /// **'Min'**
  String get scanMin;

  /// No description provided for @scanMax.
  ///
  /// In fr, this message translates to:
  /// **'Max'**
  String get scanMax;

  /// No description provided for @scanFloatMode.
  ///
  /// In fr, this message translates to:
  /// **'Précision (flottants)'**
  String get scanFloatMode;

  /// No description provided for @fmExact.
  ///
  /// In fr, this message translates to:
  /// **'Exacte'**
  String get fmExact;

  /// No description provided for @fmRounded.
  ///
  /// In fr, this message translates to:
  /// **'Arrondie'**
  String get fmRounded;

  /// No description provided for @fmExtreme.
  ///
  /// In fr, this message translates to:
  /// **'Large'**
  String get fmExtreme;

  /// No description provided for @fmTruncated.
  ///
  /// In fr, this message translates to:
  /// **'Tronquée'**
  String get fmTruncated;

  /// No description provided for @scanPause.
  ///
  /// In fr, this message translates to:
  /// **'Mettre le jeu en pause pendant le scan'**
  String get scanPause;

  /// No description provided for @scanPauseHint.
  ///
  /// In fr, this message translates to:
  /// **'Valeurs plus stables ; le jeu reprend à la fin du scan.'**
  String get scanPauseHint;

  /// No description provided for @scanStart.
  ///
  /// In fr, this message translates to:
  /// **'Lancer le scan'**
  String get scanStart;

  /// No description provided for @scanRunning.
  ///
  /// In fr, this message translates to:
  /// **'Scan en cours…'**
  String get scanRunning;

  /// No description provided for @scanCancel.
  ///
  /// In fr, this message translates to:
  /// **'Annuler le scan'**
  String get scanCancel;

  /// No description provided for @scanDone.
  ///
  /// In fr, this message translates to:
  /// **'Scan terminé : {count} résultats'**
  String scanDone(int count);

  /// No description provided for @scanDonePaused.
  ///
  /// In fr, this message translates to:
  /// **'Scan terminé : {count} résultats (jeu mis en pause pendant le scan)'**
  String scanDonePaused(int count);

  /// No description provided for @scanCancelled.
  ///
  /// In fr, this message translates to:
  /// **'Scan annulé : résultats précédents conservés.'**
  String get scanCancelled;

  /// No description provided for @scanFailed.
  ///
  /// In fr, this message translates to:
  /// **'Échec du scan : {message}'**
  String scanFailed(String message);

  /// No description provided for @scanRound.
  ///
  /// In fr, this message translates to:
  /// **'Tour {round} : {count} résultats ({type})'**
  String scanRound(int round, int count, String type);

  /// No description provided for @scanUndo.
  ///
  /// In fr, this message translates to:
  /// **'Annuler le dernier tour'**
  String get scanUndo;

  /// No description provided for @scanReset.
  ///
  /// In fr, this message translates to:
  /// **'Réinitialiser'**
  String get scanReset;

  /// No description provided for @scanResetConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Effacer tous les résultats et recommencer ?'**
  String get scanResetConfirm;

  /// No description provided for @scanNew.
  ///
  /// In fr, this message translates to:
  /// **'Nouveau scan'**
  String get scanNew;

  /// No description provided for @noModes.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck ne propose aucun mode pour l\'instant.'**
  String get noModes;

  /// No description provided for @valErrEmpty.
  ///
  /// In fr, this message translates to:
  /// **'Saisissez une valeur.'**
  String get valErrEmpty;

  /// No description provided for @valErrNumber.
  ///
  /// In fr, this message translates to:
  /// **'Nombre invalide.'**
  String get valErrNumber;

  /// No description provided for @valErrRange.
  ///
  /// In fr, this message translates to:
  /// **'Hors limites pour {type} ({min} à {max}).'**
  String valErrRange(String type, String min, String max);

  /// No description provided for @valErrRangeFloat.
  ///
  /// In fr, this message translates to:
  /// **'Hors limites pour {type}.'**
  String valErrRangeFloat(String type);

  /// No description provided for @valErrFinite.
  ///
  /// In fr, this message translates to:
  /// **'Valeur finie requise (pas NaN ni infini).'**
  String get valErrFinite;

  /// No description provided for @valErrHex.
  ///
  /// In fr, this message translates to:
  /// **'Octets hexadécimaux attendus, ex. « de ad be ef ».'**
  String get valErrHex;

  /// No description provided for @valErrWildcard.
  ///
  /// In fr, this message translates to:
  /// **'Joker « ?? » non pris en charge ici.'**
  String get valErrWildcard;

  /// No description provided for @valErrTooLong.
  ///
  /// In fr, this message translates to:
  /// **'Motif trop long (256 octets au plus).'**
  String get valErrTooLong;

  /// No description provided for @valErrMinMax.
  ///
  /// In fr, this message translates to:
  /// **'Min doit être inférieur ou égal à max.'**
  String get valErrMinMax;

  /// No description provided for @resultsNone.
  ///
  /// In fr, this message translates to:
  /// **'Aucun résultat. Lancez un scan.'**
  String get resultsNone;

  /// No description provided for @resultsHeader.
  ///
  /// In fr, this message translates to:
  /// **'{total} résultats · {type}'**
  String resultsHeader(int total, String type);

  /// No description provided for @resultsPrev.
  ///
  /// In fr, this message translates to:
  /// **'avant : {prev}'**
  String resultsPrev(String prev);

  /// No description provided for @resultsUnreadable.
  ///
  /// In fr, this message translates to:
  /// **'illisible'**
  String get resultsUnreadable;

  /// No description provided for @resultsSelected.
  ///
  /// In fr, this message translates to:
  /// **'{count} sélectionnés'**
  String resultsSelected(int count);

  /// No description provided for @resultsWriteSelected.
  ///
  /// In fr, this message translates to:
  /// **'Écrire la sélection'**
  String get resultsWriteSelected;

  /// No description provided for @resultsWriteAll.
  ///
  /// In fr, this message translates to:
  /// **'Écrire tous les résultats'**
  String get resultsWriteAll;

  /// No description provided for @resultsWriteAllTooMany.
  ///
  /// In fr, this message translates to:
  /// **'Trop de résultats ({total}) : affinez d\'abord avec un scan suivant (maximum {max}).'**
  String resultsWriteAllTooMany(int total, int max);

  /// No description provided for @resultsLoadingAll.
  ///
  /// In fr, this message translates to:
  /// **'Chargement des adresses…'**
  String get resultsLoadingAll;

  /// No description provided for @actionWrite.
  ///
  /// In fr, this message translates to:
  /// **'Écrire une valeur'**
  String get actionWrite;

  /// No description provided for @actionWatch.
  ///
  /// In fr, this message translates to:
  /// **'Ajouter au suivi'**
  String get actionWatch;

  /// No description provided for @watchAdded.
  ///
  /// In fr, this message translates to:
  /// **'Ajouté au suivi'**
  String get watchAdded;

  /// No description provided for @watchFull.
  ///
  /// In fr, this message translates to:
  /// **'Liste de suivi pleine ou adresse déjà suivie.'**
  String get watchFull;

  /// No description provided for @watchEmpty.
  ///
  /// In fr, this message translates to:
  /// **'Liste de suivi vide. Ajoutez des adresses depuis les résultats.'**
  String get watchEmpty;

  /// No description provided for @watchLabel.
  ///
  /// In fr, this message translates to:
  /// **'Libellé'**
  String get watchLabel;

  /// No description provided for @watchRename.
  ///
  /// In fr, this message translates to:
  /// **'Renommer'**
  String get watchRename;

  /// No description provided for @watchRemove.
  ///
  /// In fr, this message translates to:
  /// **'Retirer'**
  String get watchRemove;

  /// No description provided for @watchAddManual.
  ///
  /// In fr, this message translates to:
  /// **'Ajouter une adresse'**
  String get watchAddManual;

  /// No description provided for @watchAddr.
  ///
  /// In fr, this message translates to:
  /// **'Adresse (0x…)'**
  String get watchAddr;

  /// No description provided for @watchAddrInvalid.
  ///
  /// In fr, this message translates to:
  /// **'Adresse hexadécimale invalide.'**
  String get watchAddrInvalid;

  /// No description provided for @writeTitle.
  ///
  /// In fr, this message translates to:
  /// **'Écrire'**
  String get writeTitle;

  /// No description provided for @writeTarget.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 adresse} other{{count} adresses}} · {type}'**
  String writeTarget(int count, String type);

  /// No description provided for @writeNewValue.
  ///
  /// In fr, this message translates to:
  /// **'Nouvelle valeur'**
  String get writeNewValue;

  /// No description provided for @writeButton.
  ///
  /// In fr, this message translates to:
  /// **'Écrire'**
  String get writeButton;

  /// No description provided for @writeDone.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 adresse écrite} other{{count} adresses écrites}}'**
  String writeDone(int count);

  /// No description provided for @writeExecTitle.
  ///
  /// In fr, this message translates to:
  /// **'Région exécutable'**
  String get writeExecTitle;

  /// No description provided for @writeExecBody.
  ///
  /// In fr, this message translates to:
  /// **'Au moins une adresse se trouve dans une région de code exécutable. Y écrire peut faire planter le jeu. Écrire quand même ?'**
  String get writeExecBody;

  /// No description provided for @writeExecConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Écrire quand même'**
  String get writeExecConfirm;

  /// No description provided for @writeGuardTitle.
  ///
  /// In fr, this message translates to:
  /// **'Écriture refusée'**
  String get writeGuardTitle;

  /// No description provided for @writeGuardBody.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck a bloqué l\'écriture : {reasons}.'**
  String writeGuardBody(String reasons);

  /// No description provided for @writeGuardConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Je confirme qu\'il s\'agit d\'un jeu solo hors ligne.'**
  String get writeGuardConfirm;

  /// No description provided for @writePartialTitle.
  ///
  /// In fr, this message translates to:
  /// **'Écriture partielle'**
  String get writePartialTitle;

  /// No description provided for @writePartialBody.
  ///
  /// In fr, this message translates to:
  /// **'{written} sur {requested} adresses écrites. Échecs :'**
  String writePartialBody(int written, int requested);

  /// No description provided for @reasonEfault.
  ///
  /// In fr, this message translates to:
  /// **'adresse illisible'**
  String get reasonEfault;

  /// No description provided for @reasonGuard.
  ///
  /// In fr, this message translates to:
  /// **'bloquée par un garde-fou'**
  String get reasonGuard;

  /// No description provided for @reasonOutside.
  ///
  /// In fr, this message translates to:
  /// **'hors d\'une région inscriptible'**
  String get reasonOutside;

  /// No description provided for @settingsDeck.
  ///
  /// In fr, this message translates to:
  /// **'Deck appairé'**
  String get settingsDeck;

  /// No description provided for @settingsSecure.
  ///
  /// In fr, this message translates to:
  /// **'Chiffré (TLS, certificat épinglé)'**
  String get settingsSecure;

  /// No description provided for @settingsInsecure.
  ///
  /// In fr, this message translates to:
  /// **'Non chiffré'**
  String get settingsInsecure;

  /// No description provided for @settingsFingerprint.
  ///
  /// In fr, this message translates to:
  /// **'Empreinte : {fp}'**
  String settingsFingerprint(String fp);

  /// No description provided for @settingsForget.
  ///
  /// In fr, this message translates to:
  /// **'Oublier ce Deck et ré-appairer'**
  String get settingsForget;

  /// No description provided for @settingsForgetConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Oublier ce Deck ? Il faudra scanner à nouveau son QR code.'**
  String get settingsForgetConfirm;

  /// No description provided for @settingsAbout.
  ///
  /// In fr, this message translates to:
  /// **'À propos'**
  String get settingsAbout;

  /// No description provided for @settingsAboutBody.
  ///
  /// In fr, this message translates to:
  /// **'Action ReDeck — logiciel libre sous licence GPL v3 ou ultérieure. Réservé aux jeux solo en local : aucune fonction anti-anti-cheat, aucun jeu en ligne.'**
  String get settingsAboutBody;

  /// No description provided for @navCheats.
  ///
  /// In fr, this message translates to:
  /// **'Cheats'**
  String get navCheats;

  /// No description provided for @cheatsTitle.
  ///
  /// In fr, this message translates to:
  /// **'Tables de cheats'**
  String get cheatsTitle;

  /// No description provided for @cheatsNoGame.
  ///
  /// In fr, this message translates to:
  /// **'Lancez un jeu pour voir ses tables.'**
  String get cheatsNoGame;

  /// No description provided for @settingsArtCdn.
  ///
  /// In fr, this message translates to:
  /// **'Images depuis le CDN Steam'**
  String get settingsArtCdn;

  /// No description provided for @settingsArtCdnHint.
  ///
  /// In fr, this message translates to:
  /// **'Si le Deck n\'a pas l\'image du jeu, le téléphone la télécharge chez Valve (l\'AppID est alors transmis).'**
  String get settingsArtCdnHint;

  /// No description provided for @settingsPauseDefault.
  ///
  /// In fr, this message translates to:
  /// **'Pause pendant le scan par défaut'**
  String get settingsPauseDefault;

  /// No description provided for @settingsLicenses.
  ///
  /// In fr, this message translates to:
  /// **'Licences'**
  String get settingsLicenses;

  /// No description provided for @gameChipAnticheat.
  ///
  /// In fr, this message translates to:
  /// **'Anti-cheat'**
  String get gameChipAnticheat;

  /// No description provided for @writeExecAck.
  ///
  /// In fr, this message translates to:
  /// **'Je comprends le risque'**
  String get writeExecAck;

  /// No description provided for @guardBannerAllowed.
  ///
  /// In fr, this message translates to:
  /// **'Anti-cheat détecté ({reasons}) : écriture autorisée par le Deck, confirmation demandée à chaque fois. Réservé aux jeux solo hors ligne.'**
  String guardBannerAllowed(String reasons);

  /// No description provided for @resultsWatchSelected.
  ///
  /// In fr, this message translates to:
  /// **'Suivre'**
  String get resultsWatchSelected;

  /// No description provided for @resultsLive.
  ///
  /// In fr, this message translates to:
  /// **'en direct'**
  String get resultsLive;

  /// No description provided for @watchAddedN.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 adresse ajoutée au suivi} other{{count} adresses ajoutées au suivi}}'**
  String watchAddedN(int count);

  /// No description provided for @pairSecureNote.
  ///
  /// In fr, this message translates to:
  /// **'Connexion chiffrée, certificat vérifié par empreinte.'**
  String get pairSecureNote;

  /// No description provided for @errForbiddenNotGame.
  ///
  /// In fr, this message translates to:
  /// **'Ce processus n\'appartient pas au jeu détecté : le Deck refuse de s\'y attacher. Pour un jeu hors Steam, relancez le démon avec « redeck serve --allow-any-process ».'**
  String get errForbiddenNotGame;

  /// No description provided for @errForbiddenSteam.
  ///
  /// In fr, this message translates to:
  /// **'Le client Steam et son environnement d\'exécution sont toujours refusés (protection de votre session Steam).'**
  String get errForbiddenSteam;

  /// No description provided for @errForbidden.
  ///
  /// In fr, this message translates to:
  /// **'Processus refusé par le Deck.'**
  String get errForbidden;

  /// No description provided for @errStateChanged.
  ///
  /// In fr, this message translates to:
  /// **'La session a changé pendant la préparation du scan (autre appareil ?). État relu, vérifiez puis relancez.'**
  String get errStateChanged;

  /// No description provided for @errStorage.
  ///
  /// In fr, this message translates to:
  /// **'Pas assez de place sur le Deck pour ce scan. Libérez de l\'espace disque sur le Deck, ou commencez par une valeur exacte pour réduire le nombre de résultats.'**
  String get errStorage;

  /// No description provided for @errUndoUnavailable.
  ///
  /// In fr, this message translates to:
  /// **'Annulation impossible après un très gros scan : les résultats précédents n\'ont pas été conservés.'**
  String get errUndoUnavailable;

  /// No description provided for @procNotAttachableGame.
  ///
  /// In fr, this message translates to:
  /// **'Hors du jeu détecté : attache refusée'**
  String get procNotAttachableGame;

  /// No description provided for @onlineOnlyBanner.
  ///
  /// In fr, this message translates to:
  /// **'Jeu uniquement en ligne contre d\'autres joueurs : non pris en charge.'**
  String get onlineOnlyBanner;

  /// No description provided for @procNotAttachableOnline.
  ///
  /// In fr, this message translates to:
  /// **'Jeu en ligne contre d\'autres joueurs : toujours refusé'**
  String get procNotAttachableOnline;

  /// No description provided for @procNotAttachableSteam.
  ///
  /// In fr, this message translates to:
  /// **'Client Steam ou runtime : toujours refusé'**
  String get procNotAttachableSteam;

  /// No description provided for @allowAnyBanner.
  ///
  /// In fr, this message translates to:
  /// **'Le démon accepte n\'importe quel processus (--allow-any-process). Le client Steam reste refusé.'**
  String get allowAnyBanner;

  /// No description provided for @settingsAllowAny.
  ///
  /// In fr, this message translates to:
  /// **'Le démon accepte n\'importe quel processus'**
  String get settingsAllowAny;

  /// No description provided for @settingsAllowAnyHint.
  ///
  /// In fr, this message translates to:
  /// **'Option --allow-any-process active sur le Deck : l\'attache n\'est plus limitée au jeu détecté. Relancez « redeck serve » sans cette option pour revenir au mode sûr.'**
  String get settingsAllowAnyHint;

  /// No description provided for @valErrTooLongText.
  ///
  /// In fr, this message translates to:
  /// **'Texte trop long (256 caractères et 1024 octets au plus).'**
  String get valErrTooLongText;

  /// No description provided for @valErrWildcardEdge.
  ///
  /// In fr, this message translates to:
  /// **'Le premier et le dernier octet ne peuvent pas être des jokers « ?? ».'**
  String get valErrWildcardEdge;

  /// No description provided for @valErrLength.
  ///
  /// In fr, this message translates to:
  /// **'La valeur doit faire exactement {size} octets (longueur recherchée).'**
  String valErrLength(int size);

  /// No description provided for @bytesCount.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =0{0 octet} =1{1 octet} other{{count} octets}}'**
  String bytesCount(int count);

  /// No description provided for @bytesCountOf.
  ///
  /// In fr, this message translates to:
  /// **'{count} / {size} octets'**
  String bytesCountOf(int count, int size);

  /// No description provided for @typeText.
  ///
  /// In fr, this message translates to:
  /// **'texte'**
  String get typeText;

  /// No description provided for @typeTextUtf8.
  ///
  /// In fr, this message translates to:
  /// **'texte UTF-8'**
  String get typeTextUtf8;

  /// No description provided for @typeTextUtf16.
  ///
  /// In fr, this message translates to:
  /// **'texte UTF-16'**
  String get typeTextUtf16;

  /// No description provided for @typeBytes.
  ///
  /// In fr, this message translates to:
  /// **'octets'**
  String get typeBytes;

  /// No description provided for @scanText.
  ///
  /// In fr, this message translates to:
  /// **'Texte'**
  String get scanText;

  /// No description provided for @scanIgnoreCase.
  ///
  /// In fr, this message translates to:
  /// **'Ignorer la casse'**
  String get scanIgnoreCase;

  /// No description provided for @scanIgnoreCaseHint.
  ///
  /// In fr, this message translates to:
  /// **'Lettres ASCII seulement (A = a, mais É ≠ é).'**
  String get scanIgnoreCaseHint;

  /// No description provided for @scanBytesHint.
  ///
  /// In fr, this message translates to:
  /// **'ex. 48 8B 05'**
  String get scanBytesHint;

  /// No description provided for @scanBytesHintWildcards.
  ///
  /// In fr, this message translates to:
  /// **'ex. 48 8B ?? ?? 05 (?? = n\'importe quel octet)'**
  String get scanBytesHintWildcards;

  /// No description provided for @actionFreeze.
  ///
  /// In fr, this message translates to:
  /// **'Geler'**
  String get actionFreeze;

  /// No description provided for @actionUnfreeze.
  ///
  /// In fr, this message translates to:
  /// **'Dégeler'**
  String get actionUnfreeze;

  /// No description provided for @resultsFreezeSelected.
  ///
  /// In fr, this message translates to:
  /// **'Geler'**
  String get resultsFreezeSelected;

  /// No description provided for @freezeButton.
  ///
  /// In fr, this message translates to:
  /// **'Geler'**
  String get freezeButton;

  /// No description provided for @freezeDone.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur gelée} other{{count} valeurs gelées}}'**
  String freezeDone(int count);

  /// No description provided for @freezeCleared.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =0{Aucun gel actif} =1{1 valeur dégelée} other{{count} valeurs dégelées}}'**
  String freezeCleared(int count);

  /// No description provided for @freezeClearAll.
  ///
  /// In fr, this message translates to:
  /// **'Tout dégeler'**
  String get freezeClearAll;

  /// No description provided for @freezeTooMany.
  ///
  /// In fr, this message translates to:
  /// **'Trop de valeurs gelées : {max} au plus.'**
  String freezeTooMany(int max);

  /// No description provided for @freezeActive.
  ///
  /// In fr, this message translates to:
  /// **'Gelée à {value}'**
  String freezeActive(String value);

  /// No description provided for @freezeAgain.
  ///
  /// In fr, this message translates to:
  /// **'Regeler à {value}'**
  String freezeAgain(String value);

  /// No description provided for @freezeFailing.
  ///
  /// In fr, this message translates to:
  /// **'Gel en échec : {reason} ({failures}/10)'**
  String freezeFailing(String reason, int failures);

  /// No description provided for @freezeExecBody.
  ///
  /// In fr, this message translates to:
  /// **'Au moins une adresse se trouve dans une région de code exécutable. La geler réécrit cette mémoire en continu et peut faire planter le jeu. Geler quand même ?'**
  String get freezeExecBody;

  /// No description provided for @freezeExecConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Geler quand même'**
  String get freezeExecConfirm;

  /// No description provided for @freezeErrExec.
  ///
  /// In fr, this message translates to:
  /// **'région exécutable'**
  String get freezeErrExec;

  /// No description provided for @freezeErrPermission.
  ///
  /// In fr, this message translates to:
  /// **'permission refusée'**
  String get freezeErrPermission;

  /// No description provided for @freezeRemovedFailures.
  ///
  /// In fr, this message translates to:
  /// **'Gel retiré : 10 écritures de suite ont échoué.'**
  String get freezeRemovedFailures;

  /// No description provided for @freezeRemovedProcessLost.
  ///
  /// In fr, this message translates to:
  /// **'Gels retirés : le jeu s\'est arrêté.'**
  String get freezeRemovedProcessLost;

  /// No description provided for @freezeRemovedDetached.
  ///
  /// In fr, this message translates to:
  /// **'Gels retirés : détaché du processus.'**
  String get freezeRemovedDetached;

  /// No description provided for @freezeRemovedGameChanged.
  ///
  /// In fr, this message translates to:
  /// **'Gels retirés : le jeu a changé.'**
  String get freezeRemovedGameChanged;

  /// No description provided for @freezeRemovedGuard.
  ///
  /// In fr, this message translates to:
  /// **'Gels retirés : anti-cheat détecté.'**
  String get freezeRemovedGuard;

  /// No description provided for @freezeRemovedShutdown.
  ///
  /// In fr, this message translates to:
  /// **'Gels retirés : Action ReDeck s\'est arrêté sur le Deck.'**
  String get freezeRemovedShutdown;

  /// No description provided for @freezeRemovedOther.
  ///
  /// In fr, this message translates to:
  /// **'Gel retiré par le Deck.'**
  String get freezeRemovedOther;

  /// No description provided for @writeFreeze.
  ///
  /// In fr, this message translates to:
  /// **'Geler cette valeur'**
  String get writeFreeze;

  /// No description provided for @writeFreezeHint.
  ///
  /// In fr, this message translates to:
  /// **'Réécrite toutes les {ms} ms jusqu\'au dégel.'**
  String writeFreezeHint(int ms);

  /// No description provided for @errFreezeRegion.
  ///
  /// In fr, this message translates to:
  /// **'Gel refusé : une adresse n\'est pas dans une région inscriptible.'**
  String get errFreezeRegion;

  /// No description provided for @errFreezeWildcard.
  ///
  /// In fr, this message translates to:
  /// **'Impossible de geler un motif contenant des jokers « ?? ».'**
  String get errFreezeWildcard;

  /// No description provided for @watchSynced.
  ///
  /// In fr, this message translates to:
  /// **'Liste enregistrée sur le Deck'**
  String get watchSynced;

  /// No description provided for @watchSyncing.
  ///
  /// In fr, this message translates to:
  /// **'Synchronisation avec le Deck…'**
  String get watchSyncing;

  /// No description provided for @watchSyncError.
  ///
  /// In fr, this message translates to:
  /// **'Non enregistrée sur le Deck (copie locale)'**
  String get watchSyncError;

  /// No description provided for @watchLocal.
  ///
  /// In fr, this message translates to:
  /// **'Copie locale sur ce téléphone'**
  String get watchLocal;

  /// No description provided for @watchUnresolved.
  ///
  /// In fr, this message translates to:
  /// **'adresse non résolue'**
  String get watchUnresolved;

  /// No description provided for @watchUseSavedAddr.
  ///
  /// In fr, this message translates to:
  /// **'Utiliser {addr} pour cette session'**
  String watchUseSavedAddr(String addr);

  /// No description provided for @settingsFreezeInterval.
  ///
  /// In fr, this message translates to:
  /// **'Fréquence du gel'**
  String get settingsFreezeInterval;

  /// No description provided for @settingsFreezeIntervalValue.
  ///
  /// In fr, this message translates to:
  /// **'Toutes les {ms} ms (s\'applique au prochain gel)'**
  String settingsFreezeIntervalValue(int ms);

  /// No description provided for @settingsFreezeIntervalInvalid.
  ///
  /// In fr, this message translates to:
  /// **'Entre 50 et 5000 ms.'**
  String get settingsFreezeIntervalInvalid;

  /// No description provided for @gameDetach.
  ///
  /// In fr, this message translates to:
  /// **'Détacher'**
  String get gameDetach;

  /// No description provided for @gameDetachConfirmTitle.
  ///
  /// In fr, this message translates to:
  /// **'Se détacher de {name} ?'**
  String gameDetachConfirmTitle(String name);

  /// No description provided for @gameDetachConfirmFreezes.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Le gel actif sera retiré.} other{Les {count} gels actifs seront retirés.}}'**
  String gameDetachConfirmFreezes(int count);

  /// No description provided for @gameDetachConfirmScan.
  ///
  /// In fr, this message translates to:
  /// **'Le scan en cours sera annulé (le jeu n\'est jamais laissé en pause).'**
  String get gameDetachConfirmScan;

  /// No description provided for @gameDetachDone.
  ///
  /// In fr, this message translates to:
  /// **'Détaché. Le jeu continue normalement.'**
  String get gameDetachDone;

  /// No description provided for @gameAttachedChip.
  ///
  /// In fr, this message translates to:
  /// **'Attaché'**
  String get gameAttachedChip;

  /// No description provided for @gameAttachedHint.
  ///
  /// In fr, this message translates to:
  /// **'Session active : scans, écriture et gel possibles.'**
  String get gameAttachedHint;

  /// No description provided for @gameNotAttachedHint.
  ///
  /// In fr, this message translates to:
  /// **'Choisissez le processus du jeu puis « Attacher ».'**
  String get gameNotAttachedHint;

  /// No description provided for @typeAll.
  ///
  /// In fr, this message translates to:
  /// **'Tous'**
  String get typeAll;

  /// No description provided for @typeHelpTitle.
  ///
  /// In fr, this message translates to:
  /// **'Types de valeur'**
  String get typeHelpTitle;

  /// No description provided for @typeHelpBody.
  ///
  /// In fr, this message translates to:
  /// **'« Tous » cherche la valeur dans tous les types numériques à la fois : chaque résultat indique ensuite son type réel. C\'est le bon choix quand on ne connaît pas le type.\n\nint8, int16, int32, int64 : entiers de 1, 2, 4 et 8 octets (int32 = entier 4 octets, le plus courant).\nuint8 … uint64 : mêmes tailles, sans signe. Pour une valeur positive, signé ou non signé ne change rien (mêmes octets) ; seuls les nombres négatifs ou très grands diffèrent.\n\nfloat32 (float) et float64 (double) : nombres à virgule de 4 et 8 octets (noms de Cheat Engine entre parenthèses).'**
  String get typeHelpBody;

  /// No description provided for @scanAllNoUnknown.
  ///
  /// In fr, this message translates to:
  /// **'Valeur inconnue : choisissez un type précis (int32, float…) ; « Tous » ne la propose pas.'**
  String get scanAllNoUnknown;

  /// No description provided for @valErrAll.
  ///
  /// In fr, this message translates to:
  /// **'Nombre décimal attendu (ex. 8169 ou 12,5).'**
  String get valErrAll;

  /// No description provided for @zeroTitle.
  ///
  /// In fr, this message translates to:
  /// **'Aucun résultat'**
  String get zeroTitle;

  /// No description provided for @zeroBody.
  ///
  /// In fr, this message translates to:
  /// **'Ce scan n\'a gardé aucune adresse. Pistes :\n• essayer le type « Tous » ou un autre type ;\n• vérifier que la valeur a bien changé dans le jeu avant de relancer le scan ;\n• repartir d\'une valeur inconnue, puis « augmentée » / « diminuée » : la valeur affichée peut différer de la valeur stockée, ou être protégée.'**
  String get zeroBody;

  /// No description provided for @zeroNewAll.
  ///
  /// In fr, this message translates to:
  /// **'Nouveau scan en Tous'**
  String get zeroNewAll;

  /// No description provided for @zeroUndo.
  ///
  /// In fr, this message translates to:
  /// **'Annuler (revenir)'**
  String get zeroUndo;

  /// No description provided for @watchUnresolvedCount.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 entrée non résolue : son adresse vient d\'une autre session du jeu.} other{{count} entrées non résolues : leurs adresses viennent d\'une autre session du jeu.}}'**
  String watchUnresolvedCount(int count);

  /// No description provided for @watchUseAll.
  ///
  /// In fr, this message translates to:
  /// **'Utiliser toutes les adresses pour cette session'**
  String get watchUseAll;

  /// No description provided for @watchUseRiskTitle.
  ///
  /// In fr, this message translates to:
  /// **'Adresses d\'une autre session'**
  String get watchUseRiskTitle;

  /// No description provided for @watchUseRiskBody.
  ///
  /// In fr, this message translates to:
  /// **'Ces adresses ont été enregistrées pendant une autre session du jeu. Si le jeu a été relancé, elles peuvent désigner d\'autres données : la lecture est sans danger, mais écrire ou geler peut corrompre la partie ou faire planter le jeu. Vérifiez les valeurs lues avant toute écriture.'**
  String get watchUseRiskBody;

  /// No description provided for @watchUseAllConfirm.
  ///
  /// In fr, this message translates to:
  /// **'Utiliser les {count} adresses'**
  String watchUseAllConfirm(int count);

  /// No description provided for @errSessionChanged.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu a été relancé ou détaché entre-temps : ces adresses ne sont plus valables. Rien n\'a été envoyé.'**
  String get errSessionChanged;

  /// No description provided for @errUnresolved.
  ///
  /// In fr, this message translates to:
  /// **'Cette valeur est introuvable pour le moment. Chargez une partie dans le jeu, puis réessayez.'**
  String get errUnresolved;

  /// No description provided for @cheatsUpdateTitle.
  ///
  /// In fr, this message translates to:
  /// **'Mise à jour nécessaire sur le Deck'**
  String get cheatsUpdateTitle;

  /// No description provided for @cheatsUpdateBody.
  ///
  /// In fr, this message translates to:
  /// **'Mettez à jour Action ReDeck sur le Deck pour utiliser des tables de cheats ici.'**
  String get cheatsUpdateBody;

  /// No description provided for @cheatsNoTables.
  ///
  /// In fr, this message translates to:
  /// **'Aucune table pour ce jeu. Importez un fichier .CT (table Cheat Engine) enregistré sur ce téléphone.'**
  String get cheatsNoTables;

  /// No description provided for @cheatsImport.
  ///
  /// In fr, this message translates to:
  /// **'Importer une table .CT'**
  String get cheatsImport;

  /// No description provided for @cheatsImporting.
  ///
  /// In fr, this message translates to:
  /// **'Import en cours…'**
  String get cheatsImporting;

  /// No description provided for @cheatsImported.
  ///
  /// In fr, this message translates to:
  /// **'Table « {name} » importée'**
  String cheatsImported(String name);

  /// No description provided for @cheatsLoadFailed.
  ///
  /// In fr, this message translates to:
  /// **'Impossible de lire les tables du Deck.'**
  String get cheatsLoadFailed;

  /// No description provided for @tableUnnamed.
  ///
  /// In fr, this message translates to:
  /// **'Table sans nom'**
  String get tableUnnamed;

  /// No description provided for @tableCountPatches.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 cheat à activer} other{{count} cheats à activer}}'**
  String tableCountPatches(int count);

  /// No description provided for @tableCountValues.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur} other{{count} valeurs}}'**
  String tableCountValues(int count);

  /// No description provided for @tableCountUnsupported.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 élément non pris en charge} other{{count} éléments non pris en charge}}'**
  String tableCountUnsupported(int count);

  /// No description provided for @tableErrTooLarge.
  ///
  /// In fr, this message translates to:
  /// **'Ce fichier est trop gros pour une table de cheats.'**
  String get tableErrTooLarge;

  /// No description provided for @tableErrUnreadable.
  ///
  /// In fr, this message translates to:
  /// **'Impossible de lire ce fichier. Copiez-le sur le téléphone, puis réessayez.'**
  String get tableErrUnreadable;

  /// No description provided for @tableErrNoPicker.
  ///
  /// In fr, this message translates to:
  /// **'Ce téléphone n\'a pas de sélecteur de fichiers.'**
  String get tableErrNoPicker;

  /// No description provided for @tableErrNotSaved.
  ///
  /// In fr, this message translates to:
  /// **'Le fichier n\'a pas pu être enregistré à cet endroit.'**
  String get tableErrNotSaved;

  /// No description provided for @tableErrInvalid.
  ///
  /// In fr, this message translates to:
  /// **'Ce fichier n\'est pas une table Cheat Engine lisible. Choisissez un fichier .CT.'**
  String get tableErrInvalid;

  /// No description provided for @tableErrTooMany.
  ///
  /// In fr, this message translates to:
  /// **'Il y a déjà {max} tables pour ce jeu, c\'est le maximum. Supprimez-en une d\'abord.'**
  String tableErrTooMany(int max);

  /// No description provided for @tableErrGone.
  ///
  /// In fr, this message translates to:
  /// **'Cette table n\'est plus sur le Deck. Importez-la de nouveau dans l\'onglet Cheats.'**
  String get tableErrGone;

  /// No description provided for @tableErrGeneric.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck n\'a pas pu faire cette action. Réessayez ; si le problème continue, redémarrez Action ReDeck sur le Deck.'**
  String get tableErrGeneric;

  /// No description provided for @tableErrScan.
  ///
  /// In fr, this message translates to:
  /// **'Une recherche est déjà en cours. Attendez qu\'elle se termine, puis réessayez.'**
  String get tableErrScan;

  /// No description provided for @tableErrNotAttached.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu n\'est pas attaché. Allez dans l\'onglet Jeu, touchez « Attacher », puis réessayez.'**
  String get tableErrNotAttached;

  /// No description provided for @tableErrProcessLost.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu s\'est arrêté. Relancez-le, attachez-le dans l\'onglet Jeu, puis réessayez.'**
  String get tableErrProcessLost;

  /// No description provided for @tableErrPermission.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck refuse l\'accès à la mémoire du jeu. Redémarrez Action ReDeck sur le Deck, puis réessayez.'**
  String get tableErrPermission;

  /// No description provided for @tableErrDelete.
  ///
  /// In fr, this message translates to:
  /// **'Un cheat actif n\'a pas pu être désactivé, la table est donc conservée. Fermez le jeu, puis supprimez-la.'**
  String get tableErrDelete;

  /// No description provided for @tableDelete.
  ///
  /// In fr, this message translates to:
  /// **'Supprimer la table'**
  String get tableDelete;

  /// No description provided for @tableDeleteTitle.
  ///
  /// In fr, this message translates to:
  /// **'Supprimer « {name} » ?'**
  String tableDeleteTitle(String name);

  /// No description provided for @tableDeleteBody.
  ///
  /// In fr, this message translates to:
  /// **'Ses cheats actifs seront désactivés. Les valeurs déjà ajoutées au suivi restent.'**
  String get tableDeleteBody;

  /// No description provided for @tableDeleted.
  ///
  /// In fr, this message translates to:
  /// **'Table supprimée'**
  String get tableDeleted;

  /// No description provided for @tableExport.
  ///
  /// In fr, this message translates to:
  /// **'Enregistrer une copie (.CT)'**
  String get tableExport;

  /// No description provided for @tableExported.
  ///
  /// In fr, this message translates to:
  /// **'Fichier enregistré'**
  String get tableExported;

  /// No description provided for @tableTruncated.
  ///
  /// In fr, this message translates to:
  /// **'Cette table est très grande : seul le début est affiché.'**
  String get tableTruncated;

  /// No description provided for @tableAttachHint.
  ///
  /// In fr, this message translates to:
  /// **'Attachez le jeu (onglet Jeu) pour activer ces cheats et lire les valeurs.'**
  String get tableAttachHint;

  /// No description provided for @tablePatchesHint.
  ///
  /// In fr, this message translates to:
  /// **'Mettez à jour Action ReDeck sur le Deck pour activer ces cheats.'**
  String get tablePatchesHint;

  /// No description provided for @tableNothingUsable.
  ///
  /// In fr, this message translates to:
  /// **'Rien dans cette table n\'est utilisable pour le moment.'**
  String get tableNothingUsable;

  /// No description provided for @tableUnsupportedTitle.
  ///
  /// In fr, this message translates to:
  /// **'Non pris en charge ({count})'**
  String tableUnsupportedTitle(int count);

  /// No description provided for @tableUnsupportedHint.
  ///
  /// In fr, this message translates to:
  /// **'Ces éléments ne sont jamais exécutés. Ils restent dans le fichier d\'origine.'**
  String get tableUnsupportedHint;

  /// No description provided for @tableUnsupportedLine.
  ///
  /// In fr, this message translates to:
  /// **'Ligne concernée dans la table'**
  String get tableUnsupportedLine;

  /// No description provided for @patchOn.
  ///
  /// In fr, this message translates to:
  /// **'Activé'**
  String get patchOn;

  /// No description provided for @patchOff.
  ///
  /// In fr, this message translates to:
  /// **'Désactivé'**
  String get patchOff;

  /// No description provided for @patchMismatch.
  ///
  /// In fr, this message translates to:
  /// **'Prévu pour une autre version du jeu : impossible à activer ici.'**
  String get patchMismatch;

  /// No description provided for @patchUnavailable.
  ///
  /// In fr, this message translates to:
  /// **'Indisponible : le jeu n\'est pas attaché.'**
  String get patchUnavailable;

  /// No description provided for @patchNotFound.
  ///
  /// In fr, this message translates to:
  /// **'Indisponible : la partie du jeu à modifier n\'est pas chargée.'**
  String get patchNotFound;

  /// No description provided for @patchEnabled.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » activé'**
  String patchEnabled(String name);

  /// No description provided for @patchDisabled.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » désactivé, le jeu est remis comme avant'**
  String patchDisabled(String name);

  /// No description provided for @patchConfirmTitle.
  ///
  /// In fr, this message translates to:
  /// **'Activer « {name} » ?'**
  String patchConfirmTitle(String name);

  /// No description provided for @patchConfirmBody.
  ///
  /// In fr, this message translates to:
  /// **'Ce cheat change le programme du jeu pendant qu\'il tourne, en mémoire seulement : les fichiers du jeu ne sont pas touchés.\n\n• Avant de changer quoi que ce soit, le Deck vérifie que le cheat correspond à votre version du jeu.\n• Le jeu est remis comme avant quand vous désactivez le cheat ou détachez le jeu.\n• Le jeu peut planter : sauvegardez votre partie d\'abord.\n\nCette question n\'est posée qu\'une fois par table. N\'utilisez que des tables dont vous connaissez l\'origine.'**
  String get patchConfirmBody;

  /// No description provided for @patchConfirmOk.
  ///
  /// In fr, this message translates to:
  /// **'Activer'**
  String get patchConfirmOk;

  /// No description provided for @patchRefusedTitle.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » n\'a pas été activé'**
  String patchRefusedTitle(String name);

  /// No description provided for @patchNotDisabledTitle.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » n\'a pas été désactivé'**
  String patchNotDisabledTitle(String name);

  /// No description provided for @patchErrMismatch.
  ///
  /// In fr, this message translates to:
  /// **'Cette table est faite pour une autre version du jeu. Rien n\'a été changé. Cherchez une table pour votre version.'**
  String get patchErrMismatch;

  /// No description provided for @patchErrMismatchOff.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu ne contient plus ce que le cheat y avait mis, le Deck n\'y touche donc pas. Pour repartir de zéro, relancez le jeu.'**
  String get patchErrMismatchOff;

  /// No description provided for @patchErrNotFound.
  ///
  /// In fr, this message translates to:
  /// **'L\'endroit à modifier est introuvable dans le jeu. Soit la table est faite pour une autre version, soit cette partie du jeu n\'est pas encore chargée : entrez dans une partie, puis réessayez.'**
  String get patchErrNotFound;

  /// No description provided for @patchErrAmbiguous.
  ///
  /// In fr, this message translates to:
  /// **'Plusieurs endroits du jeu correspondent à ce cheat. Impossible de savoir lequel est le bon, rien n\'a donc été changé.'**
  String get patchErrAmbiguous;

  /// No description provided for @patchRestoreFailed.
  ///
  /// In fr, this message translates to:
  /// **'Un cheat n\'a pas pu être désactivé proprement : le jeu reste modifié. Relancez le jeu pour revenir à la normale.'**
  String get patchRestoreFailed;

  /// No description provided for @valueNotLocatable.
  ///
  /// In fr, this message translates to:
  /// **'Position inconnue : dépend d\'un script non pris en charge.'**
  String get valueNotLocatable;

  /// No description provided for @valueSearchable.
  ///
  /// In fr, this message translates to:
  /// **'Position à retrouver'**
  String get valueSearchable;

  /// No description provided for @valueWatched.
  ///
  /// In fr, this message translates to:
  /// **'Dans le suivi'**
  String get valueWatched;

  /// No description provided for @valueAddAll.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Ajouter la valeur au suivi} other{Ajouter les {count} valeurs au suivi}}'**
  String valueAddAll(int count);

  /// No description provided for @valuesAdded.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur ajoutée au suivi} other{{count} valeurs ajoutées au suivi}}'**
  String valuesAdded(int count);

  /// No description provided for @valuesSkipped.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Suivi plein : 1 valeur n\'a pas été ajoutée.} other{Suivi plein : {count} valeurs n\'ont pas été ajoutées.}}'**
  String valuesSkipped(int count);

  /// No description provided for @valuesRestored.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur retrouvée} other{{count} valeurs retrouvées}}'**
  String valuesRestored(int count);

  /// No description provided for @locateTitle.
  ///
  /// In fr, this message translates to:
  /// **'Retrouver les valeurs'**
  String get locateTitle;

  /// No description provided for @locateCardBody.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur de cette table change de place à chaque partie. Donnez sa valeur actuelle pour la retrouver.} other{{count} valeurs de cette table changent de place à chaque partie. Donnez-en une seule, visible à l\'écran, pour les retrouver toutes.}}'**
  String locateCardBody(int count);

  /// No description provided for @locateCardDone.
  ///
  /// In fr, this message translates to:
  /// **'Ces valeurs sont dans votre suivi.'**
  String get locateCardDone;

  /// No description provided for @locateSeeWatch.
  ///
  /// In fr, this message translates to:
  /// **'Voir le suivi'**
  String get locateSeeWatch;

  /// No description provided for @locateAgain.
  ///
  /// In fr, this message translates to:
  /// **'Retrouver à nouveau'**
  String get locateAgain;

  /// No description provided for @locateIntro.
  ///
  /// In fr, this message translates to:
  /// **'Choisissez une valeur que vous voyez en ce moment dans le jeu (par exemple l\'or), puis tapez le nombre affiché.'**
  String get locateIntro;

  /// No description provided for @locateWhich.
  ///
  /// In fr, this message translates to:
  /// **'Quelle valeur voyez-vous ?'**
  String get locateWhich;

  /// No description provided for @locateNumber.
  ///
  /// In fr, this message translates to:
  /// **'Nombre affiché dans le jeu'**
  String get locateNumber;

  /// No description provided for @locatePick.
  ///
  /// In fr, this message translates to:
  /// **'Choisissez une valeur.'**
  String get locatePick;

  /// No description provided for @locateTwice.
  ///
  /// In fr, this message translates to:
  /// **'Cette valeur est déjà choisie.'**
  String get locateTwice;

  /// No description provided for @locateAddKnown.
  ///
  /// In fr, this message translates to:
  /// **'Ajouter une autre valeur visible'**
  String get locateAddKnown;

  /// No description provided for @locateRemoveKnown.
  ///
  /// In fr, this message translates to:
  /// **'Retirer cette ligne'**
  String get locateRemoveKnown;

  /// No description provided for @locateSearch.
  ///
  /// In fr, this message translates to:
  /// **'Chercher'**
  String get locateSearch;

  /// No description provided for @locateSearching.
  ///
  /// In fr, this message translates to:
  /// **'Recherche dans la mémoire du jeu… (30 secondes au plus)'**
  String get locateSearching;

  /// No description provided for @locateNone.
  ///
  /// In fr, this message translates to:
  /// **'Rien trouvé. Vérifiez que le nombre est toujours le même dans le jeu, tapez-le sans espace ni séparateur de milliers, ou essayez une autre valeur.'**
  String get locateNone;

  /// No description provided for @locateOne.
  ///
  /// In fr, this message translates to:
  /// **'Trouvé ! Vérifiez que ces nombres sont bien ceux du jeu.'**
  String get locateOne;

  /// No description provided for @locateChosen.
  ///
  /// In fr, this message translates to:
  /// **'Vérifiez que ces nombres sont bien ceux du jeu.'**
  String get locateChosen;

  /// No description provided for @locateMany.
  ///
  /// In fr, this message translates to:
  /// **'Plusieurs endroits correspondent. Ajoutez une deuxième valeur visible dans le jeu pour trouver le bon.'**
  String get locateMany;

  /// No description provided for @locateManyPick.
  ///
  /// In fr, this message translates to:
  /// **'Ou choisissez la liste qui ressemble à votre partie :'**
  String get locateManyPick;

  /// No description provided for @locateManyMore.
  ///
  /// In fr, this message translates to:
  /// **'Il y en a d\'autres, non affichées.'**
  String get locateManyMore;

  /// No description provided for @locateCandidate.
  ///
  /// In fr, this message translates to:
  /// **'Possibilité {n}'**
  String locateCandidate(int n);

  /// No description provided for @locateBack.
  ///
  /// In fr, this message translates to:
  /// **'Voir les autres possibilités'**
  String get locateBack;

  /// No description provided for @locateUse.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Utiliser cette valeur} other{Utiliser ces {count} valeurs}}'**
  String locateUse(int count);

  /// No description provided for @locateErrTimeout.
  ///
  /// In fr, this message translates to:
  /// **'La recherche a pris trop de temps. Ajoutez une deuxième valeur, ou réessayez dans un endroit calme du jeu.'**
  String get locateErrTimeout;

  /// No description provided for @locateErrRefused.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck ne peut pas chercher avec ces valeurs. Vérifiez les nombres tapés ou choisissez une autre valeur.'**
  String get locateErrRefused;

  /// No description provided for @stalePrevious.
  ///
  /// In fr, this message translates to:
  /// **'Partie précédente'**
  String get stalePrevious;

  /// No description provided for @staleBanner.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Le jeu a été relancé : 1 valeur a changé de place. Elle n\'est ni lue ni modifiée tant qu\'elle n\'est pas retrouvée.} other{Le jeu a été relancé : {count} valeurs ont changé de place. Elles ne sont ni lues ni modifiées tant qu\'elles ne sont pas retrouvées.}}'**
  String staleBanner(int count);

  /// No description provided for @staleFind.
  ///
  /// In fr, this message translates to:
  /// **'Retrouver'**
  String get staleFind;

  /// No description provided for @staleNoSource.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur ne vient pas d\'une table : cherchez-la de nouveau avec un scan, ou importez sa table dans l\'onglet Cheats.} other{{count} valeurs ne viennent pas d\'une table : cherchez-les de nouveau avec un scan, ou importez leur table dans l\'onglet Cheats.}}'**
  String staleNoSource(int count);

  /// No description provided for @staleRemove.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Retirer cette valeur} other{Retirer ces {count} valeurs}}'**
  String staleRemove(int count);

  /// No description provided for @staleRemoveConfirm.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Retirer 1 valeur du suivi ?} other{Retirer {count} valeurs du suivi ?}}'**
  String staleRemoveConfirm(int count);

  /// No description provided for @staleExplain.
  ///
  /// In fr, this message translates to:
  /// **'Cette valeur a été trouvée avant le dernier démarrage du jeu. Elle a changé de place depuis : l\'ancienne adresse n\'est donc plus utilisée.'**
  String get staleExplain;

  /// No description provided for @watchExport.
  ///
  /// In fr, this message translates to:
  /// **'Enregistrer le suivi en .CT'**
  String get watchExport;

  /// No description provided for @reasonCtInjection.
  ///
  /// In fr, this message translates to:
  /// **'Ajoute du nouveau code au jeu d\'une façon que le Deck ne sait pas reproduire.'**
  String get reasonCtInjection;

  /// No description provided for @reasonCtLua.
  ///
  /// In fr, this message translates to:
  /// **'Script Lua : jamais exécuté.'**
  String get reasonCtLua;

  /// No description provided for @reasonCtAsm.
  ///
  /// In fr, this message translates to:
  /// **'Contient des instructions que le Deck ne sait pas traduire.'**
  String get reasonCtAsm;

  /// No description provided for @reasonCtSymbol.
  ///
  /// In fr, this message translates to:
  /// **'Dépend d\'un repère que cette table ne définit pas.'**
  String get reasonCtSymbol;

  /// No description provided for @reasonCtNoOriginal.
  ///
  /// In fr, this message translates to:
  /// **'Ne dit pas comment remettre le jeu comme avant : il serait impossible de le désactiver.'**
  String get reasonCtNoOriginal;

  /// No description provided for @reasonCtType.
  ///
  /// In fr, this message translates to:
  /// **'Type de valeur propre à Cheat Engine, pas encore pris en charge.'**
  String get reasonCtType;

  /// No description provided for @reasonCtSyntax.
  ///
  /// In fr, this message translates to:
  /// **'Écrit d\'une façon que le Deck ne comprend pas.'**
  String get reasonCtSyntax;

  /// No description provided for @reasonCtTooLarge.
  ///
  /// In fr, this message translates to:
  /// **'Trop grand pour être utilisé sans risque.'**
  String get reasonCtTooLarge;

  /// No description provided for @reasonCtForms.
  ///
  /// In fr, this message translates to:
  /// **'Fenêtres de Cheat Engine : sans objet ici.'**
  String get reasonCtForms;

  /// No description provided for @reasonCtStructures.
  ///
  /// In fr, this message translates to:
  /// **'Descriptions de structures pour Cheat Engine : non utilisées.'**
  String get reasonCtStructures;

  /// No description provided for @reasonCtFiles.
  ///
  /// In fr, this message translates to:
  /// **'Fichiers joints à la table : jamais ouverts.'**
  String get reasonCtFiles;

  /// No description provided for @reasonCtSymbols.
  ///
  /// In fr, this message translates to:
  /// **'Repères enregistrés à part dans la table : non utilisés.'**
  String get reasonCtSymbols;

  /// No description provided for @reasonCtCodeList.
  ///
  /// In fr, this message translates to:
  /// **'Liste d\'extraits de code : non utilisée.'**
  String get reasonCtCodeList;

  /// No description provided for @reasonCtUnknown.
  ///
  /// In fr, this message translates to:
  /// **'Élément inconnu d\'Action ReDeck : laissé de côté.'**
  String get reasonCtUnknown;

  /// No description provided for @patchNotChecked.
  ///
  /// In fr, this message translates to:
  /// **'Vérification en cours…'**
  String get patchNotChecked;

  /// No description provided for @patchPattern.
  ///
  /// In fr, this message translates to:
  /// **'Introuvable dans le jeu : autre version, ou partie pas encore chargée.'**
  String get patchPattern;

  /// No description provided for @patchAmbiguous.
  ///
  /// In fr, this message translates to:
  /// **'Indisponible : plusieurs endroits du jeu correspondent.'**
  String get patchAmbiguous;

  /// No description provided for @patchErrOverlap.
  ///
  /// In fr, this message translates to:
  /// **'Ce cheat change la même partie du jeu que « {name} », qui est activé. Désactivez d\'abord « {name} ».'**
  String patchErrOverlap(String name);

  /// No description provided for @patchErrOverlapOther.
  ///
  /// In fr, this message translates to:
  /// **'Un autre cheat déjà activé change la même partie du jeu. Désactivez-le d\'abord.'**
  String get patchErrOverlapOther;

  /// No description provided for @patchErrShared.
  ///
  /// In fr, this message translates to:
  /// **'Cette partie du jeu ne peut pas être changée sans risque. Rien n\'a été fait.'**
  String get patchErrShared;

  /// No description provided for @patchErrTimeout.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck a mis trop de temps à trouver l\'endroit à modifier. Réessayez à un moment calme du jeu.'**
  String get patchErrTimeout;

  /// No description provided for @patchOffConfirmTitle.
  ///
  /// In fr, this message translates to:
  /// **'Désactiver « {name} » ?'**
  String patchOffConfirmTitle(String name);

  /// No description provided for @patchOffConfirmBody.
  ///
  /// In fr, this message translates to:
  /// **'Ce cheat était déjà en place quand Action ReDeck a démarré sur le Deck. Le désactiver remet le programme du jeu comme avant, pendant qu\'il tourne. Sauvegardez votre partie d\'abord : le jeu peut planter.'**
  String get patchOffConfirmBody;

  /// No description provided for @patchOffConfirmOk.
  ///
  /// In fr, this message translates to:
  /// **'Désactiver'**
  String get patchOffConfirmOk;

  /// No description provided for @detachRestoreFailed.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Détaché, mais 1 cheat n\'a pas pu être retiré : il reste actif. Relancez le jeu pour l\'effacer.} other{Détaché, mais {count} cheats n\'ont pas pu être retirés : ils restent actifs. Relancez le jeu pour les effacer.}}'**
  String detachRestoreFailed(int count);

  /// No description provided for @locateErrBusy.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck cherche déjà des valeurs, peut-être pour un autre appareil. Attendez quelques secondes, puis réessayez.'**
  String get locateErrBusy;

  /// No description provided for @keepAction.
  ///
  /// In fr, this message translates to:
  /// **'Garder après un redémarrage'**
  String get keepAction;

  /// No description provided for @keepExplain.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu range ces valeurs ailleurs à chaque démarrage. En comparant deux démarrages, le Deck peut apprendre à les retrouver seul : vous devrez relancer le jeu une fois.'**
  String get keepExplain;

  /// No description provided for @keepMax.
  ///
  /// In fr, this message translates to:
  /// **'{max} valeurs au plus à la fois.'**
  String keepMax(int max);

  /// No description provided for @keepStart.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =0{Choisissez une valeur} =1{Garder cette valeur} other{Garder ces {count} valeurs}}'**
  String keepStart(int count);

  /// No description provided for @keepOffer.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur sera à retrouver au prochain démarrage du jeu.} other{{count} valeurs seront à retrouver au prochain démarrage du jeu.}}'**
  String keepOffer(int count);

  /// No description provided for @keepRunning.
  ///
  /// In fr, this message translates to:
  /// **'Étape 1 sur 2 : recherche…'**
  String get keepRunning;

  /// No description provided for @keepRunningBody.
  ///
  /// In fr, this message translates to:
  /// **'Une minute au plus. Restez à un moment calme du jeu, sans charger de partie.'**
  String get keepRunningBody;

  /// No description provided for @keepStep1Title.
  ///
  /// In fr, this message translates to:
  /// **'Première étape réussie'**
  String get keepStep1Title;

  /// No description provided for @keepRestartBody.
  ///
  /// In fr, this message translates to:
  /// **'Sauvegardez votre partie, relancez le jeu, puis revenez ici : la fin se fait en une minute.'**
  String get keepRestartBody;

  /// No description provided for @keepWaitTitle.
  ///
  /// In fr, this message translates to:
  /// **'1 redémarrage à faire'**
  String get keepWaitTitle;

  /// No description provided for @keepWaitDone.
  ///
  /// In fr, this message translates to:
  /// **'J\'ai relancé le jeu'**
  String get keepWaitDone;

  /// No description provided for @keepFindTitle.
  ///
  /// In fr, this message translates to:
  /// **'Étape 2 sur 2'**
  String get keepFindTitle;

  /// No description provided for @keepFindBody.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu a été relancé. Chargez votre partie, puis tapez un nombre visible dans le jeu.'**
  String get keepFindBody;

  /// No description provided for @keepFindByHand.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu a été relancé. Chargez votre partie, puis retrouvez ces valeurs avec un scan.'**
  String get keepFindByHand;

  /// No description provided for @keepFindGo.
  ///
  /// In fr, this message translates to:
  /// **'Retrouver et terminer'**
  String get keepFindGo;

  /// No description provided for @keepVerifyBody.
  ///
  /// In fr, this message translates to:
  /// **'Les valeurs sont retrouvées. Il ne reste qu\'à terminer.'**
  String get keepVerifyBody;

  /// No description provided for @keepFinish.
  ///
  /// In fr, this message translates to:
  /// **'Terminer'**
  String get keepFinish;

  /// No description provided for @keepDoneTitle.
  ///
  /// In fr, this message translates to:
  /// **'Adresse permanente trouvée'**
  String get keepDoneTitle;

  /// No description provided for @keepDoneBody.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{1 valeur s\'affichera désormais toute seule à chaque partie.} other{{count} valeurs s\'afficheront désormais toutes seules à chaque partie.}}'**
  String keepDoneBody(int count);

  /// No description provided for @keepNoneTitle.
  ///
  /// In fr, this message translates to:
  /// **'Rien trouvé cette fois'**
  String get keepNoneTitle;

  /// No description provided for @keepNoneBody.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck n\'a pas trouvé d\'adresse permanente pour : {names}. Votre suivi n\'a pas changé. Un nouvel essai, avec plusieurs valeurs à la fois, peut réussir.'**
  String keepNoneBody(String names);

  /// No description provided for @keepNoneFor.
  ///
  /// In fr, this message translates to:
  /// **'Pas d\'adresse permanente trouvée pour : {names}. Ces valeurs restent comme avant.'**
  String keepNoneFor(String names);

  /// No description provided for @keepNotSaved.
  ///
  /// In fr, this message translates to:
  /// **'Pas encore enregistré sur le Deck. Vérifiez la connexion, puis touchez « Réessayer » dans le Suivi.'**
  String get keepNotSaved;

  /// No description provided for @keepPartialTitle.
  ///
  /// In fr, this message translates to:
  /// **'Il manque des valeurs'**
  String get keepPartialTitle;

  /// No description provided for @keepPartialBody.
  ///
  /// In fr, this message translates to:
  /// **'Pas encore retrouvées : {names}. Si vous terminez sans elles, il faudra un autre redémarrage du jeu pour les garder.'**
  String keepPartialBody(String names);

  /// No description provided for @keepPartialLater.
  ///
  /// In fr, this message translates to:
  /// **'Les chercher d\'abord'**
  String get keepPartialLater;

  /// No description provided for @keepPartialOk.
  ///
  /// In fr, this message translates to:
  /// **'Terminer sans elles'**
  String get keepPartialOk;

  /// No description provided for @keepScanTitle.
  ///
  /// In fr, this message translates to:
  /// **'À retrouver avec un scan'**
  String get keepScanTitle;

  /// No description provided for @keepScanBody.
  ///
  /// In fr, this message translates to:
  /// **'Cherchez chaque valeur dans l\'onglet Scan avec le type indiqué. Dans les résultats, touchez la bonne ligne, puis « C\'est … ».'**
  String get keepScanBody;

  /// No description provided for @keepScanGo.
  ///
  /// In fr, this message translates to:
  /// **'Aller au scan'**
  String get keepScanGo;

  /// No description provided for @keepThisIs.
  ///
  /// In fr, this message translates to:
  /// **'C\'est « {name} »'**
  String keepThisIs(String name);

  /// No description provided for @keepFoundOne.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Retrouvée. Il en reste 1.} other{Retrouvée. Il en reste {count}.}}'**
  String keepFoundOne(int count);

  /// No description provided for @keepAbandon.
  ///
  /// In fr, this message translates to:
  /// **'Abandonner'**
  String get keepAbandon;

  /// No description provided for @keepAbandonBody.
  ///
  /// In fr, this message translates to:
  /// **'Abandonner ? Les valeurs restent dans le suivi, mais elles seront à retrouver à chaque démarrage du jeu.'**
  String get keepAbandonBody;

  /// No description provided for @keepLost.
  ///
  /// In fr, this message translates to:
  /// **'Introuvable pour le moment. Chargez votre partie. Si rien ne change, le jeu a peut-être été mis à jour.'**
  String get keepLost;

  /// No description provided for @keepSameTitle.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu n\'a pas encore été relancé'**
  String get keepSameTitle;

  /// No description provided for @keepSameProcess.
  ///
  /// In fr, this message translates to:
  /// **'Quittez complètement le jeu, lancez-le de nouveau, puis revenez ici.'**
  String get keepSameProcess;

  /// No description provided for @keepNoGameTitle.
  ///
  /// In fr, this message translates to:
  /// **'Aucun jeu lancé'**
  String get keepNoGameTitle;

  /// No description provided for @keepNoGameBody.
  ///
  /// In fr, this message translates to:
  /// **'Lancez le jeu sur le Deck et chargez votre partie, puis réessayez.'**
  String get keepNoGameBody;

  /// No description provided for @keepErrTitle.
  ///
  /// In fr, this message translates to:
  /// **'La recherche s\'est arrêtée'**
  String get keepErrTitle;

  /// No description provided for @keepErrFailed.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck n\'a pas pu terminer. Rien n\'a changé dans votre suivi : réessayez à un moment calme du jeu.'**
  String get keepErrFailed;

  /// No description provided for @keepErrTimeout.
  ///
  /// In fr, this message translates to:
  /// **'Le Deck a mis trop de temps. Rien n\'a changé dans votre suivi : réessayez à un moment calme du jeu, ou avec moins de valeurs.'**
  String get keepErrTimeout;

  /// No description provided for @keepErrGone.
  ///
  /// In fr, this message translates to:
  /// **'Cette recherche n\'est plus sur le Deck. Recommencez avec « Garder après un redémarrage ».'**
  String get keepErrGone;

  /// No description provided for @keepErrNoPath.
  ///
  /// In fr, this message translates to:
  /// **'Aucune valeur n\'est à la place attendue. Rien n\'a changé dans votre suivi, et la recherche est gardée. Vérifiez les valeurs du suivi : si elles sont fausses, touchez « Retrouver », puis recommencez. Si elles sont justes, abandonnez cette recherche et refaites-en une.'**
  String get keepErrNoPath;

  /// No description provided for @keepErrChanged.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu a redémarré entre-temps. Rien n\'a changé dans votre suivi : recommencez.'**
  String get keepErrChanged;

  /// No description provided for @freezeErrUnresolved.
  ///
  /// In fr, this message translates to:
  /// **'introuvable pour le moment'**
  String get freezeErrUnresolved;

  /// No description provided for @makeAction.
  ///
  /// In fr, this message translates to:
  /// **'Créer un cheat'**
  String get makeAction;

  /// No description provided for @makeTitle.
  ///
  /// In fr, this message translates to:
  /// **'Créer un cheat'**
  String get makeTitle;

  /// No description provided for @makeTable.
  ///
  /// In fr, this message translates to:
  /// **'Mes cheats'**
  String get makeTable;

  /// No description provided for @makeHint.
  ///
  /// In fr, this message translates to:
  /// **'Pas de table pour ce jeu ? Créez vos propres cheats : cherchez une valeur, touchez-la dans les résultats, puis « Créer un cheat ».'**
  String get makeHint;

  /// No description provided for @makePlay.
  ///
  /// In fr, this message translates to:
  /// **'Retournez au jeu et faites changer « {name} » : perdez-en, gagnez-en. Ce qui la modifie s\'affichera ici. Rien n\'est changé dans le jeu pour l\'instant.'**
  String makePlay(String name);

  /// No description provided for @makeChoose.
  ///
  /// In fr, this message translates to:
  /// **'Voici ce qui modifie cette valeur dans le jeu. Touchez celui que vous voulez changer. Vous pouvez continuer à jouer pour en trouver d\'autres.'**
  String get makeChoose;

  /// No description provided for @makeUp.
  ///
  /// In fr, this message translates to:
  /// **'Fait monter la valeur'**
  String get makeUp;

  /// No description provided for @makeDown.
  ///
  /// In fr, this message translates to:
  /// **'Fait baisser la valeur'**
  String get makeDown;

  /// No description provided for @makeBoth.
  ///
  /// In fr, this message translates to:
  /// **'Fait monter et baisser la valeur'**
  String get makeBoth;

  /// No description provided for @makeSame.
  ///
  /// In fr, this message translates to:
  /// **'Réécrit la valeur sans la changer'**
  String get makeSame;

  /// No description provided for @makeHits.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Vu une fois} other{Vu {count} fois}}'**
  String makeHits(int count);

  /// No description provided for @makeAlone.
  ///
  /// In fr, this message translates to:
  /// **'Ne touche que cette valeur'**
  String get makeAlone;

  /// No description provided for @makeShared.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Modifie aussi une autre valeur} other{Modifie aussi {count} autres valeurs}}'**
  String makeShared(int count);

  /// No description provided for @makeSharedHelp.
  ///
  /// In fr, this message translates to:
  /// **'{count, plural, =1{Attention : le jeu s\'en sert aussi pour une autre valeur, peut-être celle d\'un ennemi. Le cheat agira sur les deux.} other{Attention : le jeu s\'en sert aussi pour {count} autres valeurs, peut-être celles des ennemis. Le cheat agira sur toutes.}}'**
  String makeSharedHelp(int count);

  /// No description provided for @makeOwn.
  ///
  /// In fr, this message translates to:
  /// **'C\'est un de vos cheats actifs : désactivez-le pour en créer un autre ici'**
  String get makeOwn;

  /// No description provided for @makeUnusable.
  ///
  /// In fr, this message translates to:
  /// **'Impossible d\'en faire un cheat'**
  String get makeUnusable;

  /// No description provided for @makeEnded.
  ///
  /// In fr, this message translates to:
  /// **'La surveillance est terminée. Vous pouvez encore choisir ci-dessous.'**
  String get makeEnded;

  /// No description provided for @makeTooFrequent.
  ///
  /// In fr, this message translates to:
  /// **'Le jeu réécrit cette valeur sans arrêt : la surveillance s\'est arrêtée pour ne pas le ralentir.'**
  String get makeTooFrequent;

  /// No description provided for @makeAgain.
  ///
  /// In fr, this message translates to:
  /// **'Surveiller de nouveau'**
  String get makeAgain;

  /// No description provided for @makeWhat.
  ///
  /// In fr, this message translates to:
  /// **'Que doit faire le cheat ?'**
  String get makeWhat;

  /// No description provided for @effectNoDecrease.
  ///
  /// In fr, this message translates to:
  /// **'Ne baisse plus'**
  String get effectNoDecrease;

  /// No description provided for @effectNoDecreaseHelp.
  ///
  /// In fr, this message translates to:
  /// **'Les gains passent, les pertes sont annulées. Idéal pour la vie ou l\'argent.'**
  String get effectNoDecreaseHelp;

  /// No description provided for @effectNoIncrease.
  ///
  /// In fr, this message translates to:
  /// **'Ne monte plus'**
  String get effectNoIncrease;

  /// No description provided for @effectNoIncreaseHelp.
  ///
  /// In fr, this message translates to:
  /// **'Les baisses passent, les hausses sont annulées. Pour un temps d\'attente ou une alerte.'**
  String get effectNoIncreaseHelp;

  /// No description provided for @effectBlock.
  ///
  /// In fr, this message translates to:
  /// **'Ne change plus'**
  String get effectBlock;

  /// No description provided for @effectBlockHelp.
  ///
  /// In fr, this message translates to:
  /// **'Cette partie du jeu ne modifie plus rien, ni en plus ni en moins.'**
  String get effectBlockHelp;

  /// No description provided for @effectMultiply.
  ///
  /// In fr, this message translates to:
  /// **'Gains multipliés'**
  String get effectMultiply;

  /// No description provided for @effectMultiplyHelp.
  ///
  /// In fr, this message translates to:
  /// **'Ce que vous gagnez est multiplié, les pertes restent normales.'**
  String get effectMultiplyHelp;

  /// No description provided for @effectSet.
  ///
  /// In fr, this message translates to:
  /// **'Valeur fixe'**
  String get effectSet;

  /// No description provided for @effectSetHelp.
  ///
  /// In fr, this message translates to:
  /// **'À chaque changement, le jeu met toujours cette valeur.'**
  String get effectSetHelp;

  /// No description provided for @effectFactor.
  ///
  /// In fr, this message translates to:
  /// **'Multiplier par'**
  String get effectFactor;

  /// No description provided for @effectFactorHelp.
  ///
  /// In fr, this message translates to:
  /// **'De 2 à 1000'**
  String get effectFactorHelp;

  /// No description provided for @effectValue.
  ///
  /// In fr, this message translates to:
  /// **'Valeur'**
  String get effectValue;

  /// No description provided for @makeName.
  ///
  /// In fr, this message translates to:
  /// **'Nom du cheat'**
  String get makeName;

  /// No description provided for @makeCreate.
  ///
  /// In fr, this message translates to:
  /// **'Créer ce cheat'**
  String get makeCreate;

  /// No description provided for @makeDone.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » est créé. Activez-le quand vous voulez.'**
  String makeDone(String name);

  /// No description provided for @makeRefused.
  ///
  /// In fr, this message translates to:
  /// **'Ce cheat n\'a pas été créé'**
  String get makeRefused;

  /// No description provided for @makeUnfreeze.
  ///
  /// In fr, this message translates to:
  /// **'« {name} » est figée : le jeu ne peut pas la faire changer. Il faut la libérer d\'abord.'**
  String makeUnfreeze(String name);

  /// No description provided for @makeDelete.
  ///
  /// In fr, this message translates to:
  /// **'Supprimer le cheat « {name} » ? S\'il est actif, le jeu est remis comme avant.'**
  String makeDelete(String name);

  /// No description provided for @makeAll.
  ///
  /// In fr, this message translates to:
  /// **'Un cheat pour chacune des {count} valeurs'**
  String makeAll(int count);

  /// No description provided for @makeAllHelp.
  ///
  /// In fr, this message translates to:
  /// **'Utile quand elles changent ensemble et que vous ne savez pas laquelle compte.'**
  String get makeAllHelp;

  /// No description provided for @makeStep.
  ///
  /// In fr, this message translates to:
  /// **'Valeur {index} sur {count}'**
  String makeStep(int index, int count);

  /// No description provided for @makeSkip.
  ///
  /// In fr, this message translates to:
  /// **'Passer'**
  String get makeSkip;

  /// No description provided for @makeFinish.
  ///
  /// In fr, this message translates to:
  /// **'Terminer'**
  String get makeFinish;
}

class _AppLocalizationsDelegate
    extends LocalizationsDelegate<AppLocalizations> {
  const _AppLocalizationsDelegate();

  @override
  Future<AppLocalizations> load(Locale locale) {
    return SynchronousFuture<AppLocalizations>(lookupAppLocalizations(locale));
  }

  @override
  bool isSupported(Locale locale) =>
      <String>['en', 'fr'].contains(locale.languageCode);

  @override
  bool shouldReload(_AppLocalizationsDelegate old) => false;
}

AppLocalizations lookupAppLocalizations(Locale locale) {
  // Lookup logic when only language code is specified.
  switch (locale.languageCode) {
    case 'en':
      return AppLocalizationsEn();
    case 'fr':
      return AppLocalizationsFr();
  }

  throw FlutterError(
    'AppLocalizations.delegate failed to load unsupported locale "$locale". This is likely '
    'an issue with the localizations generation tool. Please file an issue '
    'on GitHub with a reproducible sample app and the gen-l10n configuration '
    'that was used.',
  );
}
