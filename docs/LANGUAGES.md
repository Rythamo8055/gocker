# Languages

What Gocker speaks today, what is translated already and what still waits. This list is brought up to date with new versions.

| | Languages |
| --- | --- |
| In Gocker now | 9 |
| Translated, not in a release yet | 28 |
| Waiting | 128 |

## In Gocker now

The panel, its mails and the terminal speak these. Every sentence is there: a version is not released while one is missing. Everybody chooses their own language.

| Language | In English | Code |
| --- | --- | --- |
| English | English | `en` |
| Deutsch | German | `de` |
| Español | Spanish | `es` |
| Français | French | `fr` |
| Português | Portuguese | `pt` |
| Türkçe | Turkish | `tr` |
| 中文 | Chinese | `zh` |
| 日本語 | Japanese | `ja` |
| 한국어 | Korean | `ko` |

## Translated, not in a release yet

These cannot be chosen in the panel yet. The number says how much of the text was translated; what is missing would be shown in English. Sentences that are newer than a translation are not counted.

| Language | In English | Code | Translated |
| --- | --- | --- | --- |
| العربية | Arabic (Modern Standard) | `ar` | 99% |
| فارسی | Persian | `fa` | 99% |
| עברית | Hebrew | `he` | 99% |
| اردو | Urdu | `ur` | 99% |
| हिन्दी | Hindi | `hi` | 99% |
| Русский | Russian | `ru` | 99% |
| Italiano | Italian | `it` | 99% |
| Nederlands | Dutch | `nl` | 99% |
| Polski | Polish | `pl` | 99% |
| Українська | Ukrainian | `uk` | 99% |
| Bahasa Indonesia | Indonesian | `id` | 99% |
| Tiếng Việt | Vietnamese | `vi` | 99% |
| বাংলা | Bengali | `bn` | 99% |
| ไทย | Thai | `th` | 99% |
| Svenska | Swedish | `sv` | 99% |
| Čeština | Czech | `cs` | 99% |
| Română | Romanian | `ro` | 99% |
| Ελληνικά | Greek | `el` | 99% |
| Magyar | Hungarian | `hu` | 99% |
| Dansk | Danish | `da` | 99% |
| Suomi | Finnish | `fi` | 99% |
| Norsk bokmål | Norwegian Bokmål | `nb` | 99% |
| Slovenčina | Slovak | `sk` | 99% |
| Български | Bulgarian | `bg` | 99% |
| Hrvatski | Croatian | `hr` | 99% |
| Српски | Serbian (Cyrillic) | `sr` | 99% |
| Lietuvių | Lithuanian | `lt` | 99% |
| Latviešu | Latvian | `lv` | 99% |

## Waiting

Traditional Chinese (Taiwan), Slovenian, Estonian, Catalan, Azerbaijani (Latin), Kazakh (Cyrillic), Uzbek (Latin), Malay, Filipino, Tamil, Telugu, Marathi, Gujarati, Kannada, Malayalam, Punjabi (Gurmukhi), Sinhala, Nepali, Burmese, Khmer, Lao, Georgian, Armenian (Eastern), Albanian, Macedonian, Bosnian (Latin), Belarusian, Galician, Basque, Icelandic, Irish, Welsh, Maltese, Luxembourgish, Afrikaans, Swahili, Amharic, Hausa (Latin), Yoruba, Igbo, Zulu, Xhosa, Somali, Kyrgyz, Tajik, Turkmen (Latin), Mongolian (Cyrillic), Tatar (Cyrillic), Uyghur (Arabic script), Pashto, Sindhi (Arabic script), Central Kurdish (Sorani), Northern Kurdish (Kurmanji, Latin), Yiddish, Javanese (Latin), Sundanese (Latin), Cebuano, Malagasy, Assamese, Odia, Esperanto, Latin, Norwegian Nynorsk, Faroese, Western Frisian, Scottish Gaelic, Breton, Occitan, Corsican, Haitian Creole, Māori, Samoan, Tongan, Fijian, Hawaiian, Shona, Southern Sotho, Northern Sotho, Tswana, Tsonga, Venda, Swati, Chichewa, Kinyarwanda, Kirundi, Luganda, Lingala, Oromo, Tigrinya, Wolof, Fulah (Latin), Bambara (Latin), Ewe, Akan (Twi), Sanskrit, Maithili, Bhojpuri, Dogri, Konkani (Devanagari), Kashmiri (Arabic script), Manipuri (Bengali script), Santali (Ol Chiki), Mizo, Dhivehi, Tibetan, Dzongkha, Ilocano, Hiligaynon, Waray, Bashkir, Chuvash, Crimean Tatar (Latin), Ossetian, Yakut (Sakha), Romansh, Sardinian, Sicilian, Friulian, Asturian, Aragonese, Upper Sorbian, Northern Sami, Greenlandic, Quechua, Guarani, Aymara, Papiamento, Tok Pisin.

## How they are made

English and Turkish are written together with the program. The other languages are translated by AI programs. Then a script looks at every sentence: values, commands and addresses have to be unchanged, and the script of the language has to be the right one. No script can tell whether a sentence sounds natural, and not every language was read by somebody who speaks it.

So your eyes help most. If a word sounds wrong in your language, [open an issue](https://github.com/boracomet/gocker/issues) or send a pull request. The files of the languages in use are in [`internal/lang`](../internal/lang): the English sentence on the left, yours on the right. If your language is not in any list, ask for it.
