import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Mic, MicOff } from 'lucide-react';
import { Button } from '../../ui';

// Minimal typing of the Web Speech API (not part of the TypeScript DOM library).
interface SpeechAlternative {
  transcript: string;
}
interface SpeechResult {
  isFinal: boolean;
  0: SpeechAlternative;
}
interface SpeechResultEvent {
  resultIndex: number;
  results: ArrayLike<SpeechResult>;
}
interface Recognition {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((e: SpeechResultEvent) => void) | null;
  onend: (() => void) | null;
  onerror: (() => void) | null;
  start: () => void;
  stop: () => void;
  /** Chrome: recognize on the device instead of the browser vendor's service. */
  processLocally?: boolean;
}
type RecognitionCtor = (new () => Recognition) & {
  /** Chrome: whether on-device recognition is ready for the languages. */
  available?: (options: { langs: string[]; processLocally: boolean }) => Promise<string>;
};

/** True when the browser can recognize speech in lang on the device right now. */
const localReady = async (Ctor: RecognitionCtor, lang: string): Promise<boolean> => {
  if (typeof Ctor.available !== 'function') return false;
  try {
    return (await Ctor.available({ langs: [lang], processLocally: true })) === 'available';
  } catch {
    return false;
  }
};

const recognitionCtor = (): RecognitionCtor | undefined => {
  const w = window as unknown as { SpeechRecognition?: RecognitionCtor; webkitSpeechRecognition?: RecognitionCtor };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition;
};

/** Dictation button; renders nothing where the browser has no speech recognition. */
export const VoiceInput = ({ onText }: { onText: (text: string) => void }) => {
  const { t, i18n } = useTranslation('incidents');
  const [listening, setListening] = useState(false);
  const [starting, setStarting] = useState(false);
  const mounted = useRef(true);
  const rec = useRef<Recognition | null>(null);
  const onTextRef = useRef(onText);
  const Ctor = recognitionCtor();

  useEffect(() => {
    onTextRef.current = onText;
  }, [onText]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      rec.current?.stop();
    };
  }, []);

  if (!Ctor) return null;

  const toggle = async () => {
    if (listening) {
      rec.current?.stop();
      return;
    }
    if (starting) return;
    const lang = i18n.language === 'en' ? 'en-US' : 'de-DE';
    const r = new Ctor();
    // Recognize on the device when its language pack is ready; otherwise the browser may
    // send the audio to its vendor, so ask for each dictation.
    setStarting(true);
    const local = 'processLocally' in r && (await localReady(Ctor, lang));
    setStarting(false);
    // The editor may have been left while the check ran: never start the microphone then.
    if (!mounted.current) return;
    if (local) {
      r.processLocally = true;
    } else if (!window.confirm(t('voice_consent'))) {
      return;
    }
    r.lang = lang;
    r.continuous = true;
    r.interimResults = false;
    r.onresult = (e) => {
      let text = '';
      for (let i = e.resultIndex; i < e.results.length; i++) {
        if (e.results[i].isFinal) text += e.results[i][0].transcript;
      }
      if (text.trim()) onTextRef.current(text.trim());
    };
    r.onend = () => setListening(false);
    r.onerror = () => setListening(false);
    rec.current = r;
    r.start();
    setListening(true);
  };

  return (
    <Button variant={listening ? 'danger' : 'secondary'} size="sm" icon={listening ? <MicOff size={14} /> : <Mic size={14} />} onClick={() => void toggle()} disabled={starting} className="min-h-10" aria-pressed={listening}>
      {listening ? t('voice_stop') : t('voice_start')}
    </Button>
  );
};
