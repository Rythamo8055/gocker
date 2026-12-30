# Languages

What Gocker speaks today and what still waits. This list is brought up to date with new versions.

| | Languages |
| --- | --- |
| Part of Gocker | 9 |
| Fetched when somebody chooses them | 34 |
| Waiting | 122 |

## Part of Gocker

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

## Fetched when somebody chooses them

Choose one in the panel like any other. Gocker then fetches its file from this repository, checks it and keeps it, so the program stays small. That needs the internet once, and again after an update. Hebrew, Arabic, Persian and Urdu run from right to left. The number says how much of the text is translated; the rest shows in English.

| Language | In English | Code | Translated |
| --- | --- | --- | --- |
| العربية | Arabic (Modern Standard) | `ar` | 97% |
| فارسی | Persian | `fa` | 97% |
| עברית | Hebrew | `he` | 97% |
| اردو | Urdu | `ur` | 97% |
| हिन्दी | Hindi | `hi` | 97% |
| Русский | Russian | `ru` | 97% |
| Italiano | Italian | `it` | 98% |
| Nederlands | Dutch | `nl` | 98% |
| Polski | Polish | `pl` | 97% |
| Українська | Ukrainian | `uk` | 98% |
| Bahasa Indonesia | Indonesian | `id` | 97% |
| Tiếng Việt | Vietnamese | `vi` | 97% |
| বাংলা | Bengali | `bn` | 97% |
| ไทย | Thai | `th` | 97% |
| Svenska | Swedish | `sv` | 98% |
| Čeština | Czech | `cs` | 98% |
| Română | Romanian | `ro` | 97% |
| Ελληνικά | Greek | `el` | 98% |
| Magyar | Hungarian | `hu` | 97% |
| Dansk | Danish | `da` | 98% |
| Suomi | Finnish | `fi` | 97% |
| Norsk bokmål | Norwegian Bokmål | `nb` | 98% |
| Slovenčina | Slovak | `sk` | 98% |
| Български | Bulgarian | `bg` | 97% |
| Hrvatski | Croatian | `hr` | 98% |
| Српски | Serbian (Cyrillic) | `sr` | 97% |
| Slovenščina | Slovenian | `sl` | 98% |
| Lietuvių | Lithuanian | `lt` | 98% |
| Latviešu | Latvian | `lv` | 98% |
| Català | Catalan | `ca` | 98% |
| Azərbaycanca | Azerbaijani (Latin) | `az` | 98% |
| Қазақ тілі | Kazakh (Cyrillic) | `kk` | 98% |
| Oʻzbekcha | Uzbek (Latin) | `uz` | 98% |
| Bahasa Melayu | Malay | `ms` | 98% |

## Waiting

Traditional Chinese (Taiwan), Estonian, Filipino, Tamil, Telugu, Marathi, Gujarati, Kannada, Malayalam, Punjabi (Gurmukhi), Sinhala, Nepali, Burmese, Khmer, Lao, Georgian, Armenian (Eastern), Albanian, Macedonian, Bosnian (Latin), Belarusian, Galician, Basque, Icelandic, Irish, Welsh, Maltese, Luxembourgish, Afrikaans, Swahili, Amharic, Hausa (Latin), Yoruba, Igbo, Zulu, Xhosa, Somali, Kyrgyz, Tajik, Turkmen (Latin), Mongolian (Cyrillic), Tatar (Cyrillic), Uyghur (Arabic script), Pashto, Sindhi (Arabic script), Central Kurdish (Sorani), Northern Kurdish (Kurmanji, Latin), Yiddish, Javanese (Latin), Sundanese (Latin), Cebuano, Malagasy, Assamese, Odia, Esperanto, Latin, Norwegian Nynorsk, Faroese, Western Frisian, Scottish Gaelic, Breton, Occitan, Corsican, Haitian Creole, Māori, Samoan, Tongan, Fijian, Hawaiian, Shona, Southern Sotho, Northern Sotho, Tswana, Tsonga, Venda, Swati, Chichewa, Kinyarwanda, Kirundi, Luganda, Lingala, Oromo, Tigrinya, Wolof, Fulah (Latin), Bambara (Latin), Ewe, Akan (Twi), Sanskrit, Maithili, Bhojpuri, Dogri, Konkani (Devanagari), Kashmiri (Arabic script), Manipuri (Bengali script), Santali (Ol Chiki), Mizo, Dhivehi, Tibetan, Dzongkha, Ilocano, Hiligaynon, Waray, Bashkir, Chuvash, Crimean Tatar (Latin), Ossetian, Yakut (Sakha), Romansh, Sardinian, Sicilian, Friulian, Asturian, Aragonese, Upper Sorbian, Northern Sami, Greenlandic, Quechua, Guarani, Aymara, Papiamento, Tok Pisin.

## How they are made

English and Turkish are written together with the program. The other languages are translated by AI programs. Then a script looks at every sentence: values, commands and addresses have to be unchanged, and the script of the language has to be the right one. No script can tell whether a sentence sounds natural, and not every language was read by somebody who speaks it.

So your eyes help most. If a word sounds wrong in your language, [open an issue](https://github.com/boracomet/gocker/issues) or send a pull request. The files are in [`internal/lang`](../internal/lang) and [`internal/lang/new`](../internal/lang/new): the English sentence on the left, yours on the right. If your language is not in any list, ask for it.
