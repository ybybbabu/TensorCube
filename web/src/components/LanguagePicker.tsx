import { Languages } from "lucide-react";
import { languages, type LanguageId } from "../language";

export function LanguagePicker({ value, onChange }: { value: LanguageId; onChange(language: LanguageId): void }) {
  return <section className="language-picker" aria-label="Language">
    <div className="settings-section-heading"><Languages size={18} aria-hidden="true" /><div><h2>Language</h2><p>选择界面语言。语言列表可继续扩展。</p></div></div>
    <div className="language-options" role="radiogroup" aria-label="Language">
      {languages.map((language) => <button key={language.id} type="button" role="radio" aria-checked={value === language.id} data-selected={value === language.id} onClick={() => onChange(language.id)}>{language.label}</button>)}
    </div>
  </section>;
}
