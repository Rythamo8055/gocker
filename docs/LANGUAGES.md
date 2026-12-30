# Languages

What Gocker speaks today and what still waits. This list is brought up to date with new versions.

| | Languages |
| --- | --- |
| Part of Gocker | 9 |
| Fetched when somebody chooses them | 53 |
| Waiting | 103 |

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
| العربية | Arabic (Modern Standard) | `ar` | 95% |
| فارسی | Persian | `fa` | 95% |
| עברית | Hebrew | `he` | 95% |
| اردو | Urdu | `ur` | 95% |
| हिन्दी | Hindi | `hi` | 95% |
| Русский | Russian | `ru` | 95% |
| Italiano | Italian | `it` | 95% |
| Nederlands | Dutch | `nl` | 95% |
| Polski | Polish | `pl` | 95% |
| Українська | Ukrainian | `uk` | 95% |
| Bahasa Indonesia | Indonesian | `id` | 95% |
| Tiếng Việt | Vietnamese | `vi` | 95% |
| বাংলা | Bengali | `bn` | 95% |
| ไทย | Thai | `th` | 95% |
| Svenska | Swedish | `sv` | 95% |
| Čeština | Czech | `cs` | 96% |
| Română | Romanian | `ro` | 95% |
| Ελληνικά | Greek | `el` | 95% |
| Magyar | Hungarian | `hu` | 95% |
| Dansk | Danish | `da` | 95% |
| Suomi | Finnish | `fi` | 95% |
| Norsk bokmål | Norwegian Bokmål | `nb` | 95% |
| Slovenčina | Slovak | `sk` | 96% |
| Български | Bulgarian | `bg` | 95% |
| Hrvatski | Croatian | `hr` | 96% |
| Српски | Serbian (Cyrillic) | `sr` | 95% |
| Slovenščina | Slovenian | `sl` | 95% |
| Lietuvių | Lithuanian | `lt` | 96% |
| Latviešu | Latvian | `lv` | 96% |
| Català | Catalan | `ca` | 95% |
| Azərbaycanca | Azerbaijani (Latin) | `az` | 95% |
| Қазақ тілі | Kazakh (Cyrillic) | `kk` | 95% |
| Oʻzbekcha | Uzbek (Latin) | `uz` | 95% |
| Bahasa Melayu | Malay | `ms` | 95% |
| Filipino | Filipino | `fil` | 95% |
| தமிழ் | Tamil | `ta` | 95% |
| తెలుగు | Telugu | `te` | 95% |
| मराठी | Marathi | `mr` | 95% |
| ગુજરાતી | Gujarati | `gu` | 95% |
| ಕನ್ನಡ | Kannada | `kn` | 95% |
| മലയാളം | Malayalam | `ml` | 95% |
| ਪੰਜਾਬੀ | Punjabi (Gurmukhi) | `pa` | 95% |
| සිංහල | Sinhala | `si` | 95% |
| नेपाली | Nepali | `ne` | 95% |
| မြန်မာ | Burmese | `my` | 95% |
| ខ្មែរ | Khmer | `km` | 95% |
| ລາວ | Lao | `lo` | 95% |
| ქართული | Georgian | `ka` | 95% |
| Հայերեն | Armenian (Eastern) | `hy` | 95% |
| Shqip | Albanian | `sq` | 95% |
| Македонски | Macedonian | `mk` | 95% |
| Bosanski | Bosnian (Latin) | `bs` | 95% |
| Беларуская | Belarusian | `be` | 95% |

## Waiting

Traditional Chinese (Taiwan), Estonian, Galician, Basque, Icelandic, Irish, Welsh, Maltese, Luxembourgish, Afrikaans, Swahili, Amharic, Hausa (Latin), Yoruba, Igbo, Zulu, Xhosa, Somali, Kyrgyz, Tajik, Turkmen (Latin), Mongolian (Cyrillic), Tatar (Cyrillic), Uyghur (Arabic script), Pashto, Sindhi (Arabic script), Central Kurdish (Sorani), Northern Kurdish (Kurmanji, Latin), Yiddish, Javanese (Latin), Sundanese (Latin), Cebuano, Malagasy, Assamese, Odia, Esperanto, Latin, Norwegian Nynorsk, Faroese, Western Frisian, Scottish Gaelic, Breton, Occitan, Corsican, Haitian Creole, Māori, Samoan, Tongan, Fijian, Hawaiian, Shona, Southern Sotho, Northern Sotho, Tswana, Tsonga, Venda, Swati, Chichewa, Kinyarwanda, Kirundi, Luganda, Lingala, Oromo, Tigrinya, Wolof, Fulah (Latin), Bambara (Latin), Ewe, Akan (Twi), Sanskrit, Maithili, Bhojpuri, Dogri, Konkani (Devanagari), Kashmiri (Arabic script), Manipuri (Bengali script), Santali (Ol Chiki), Mizo, Dhivehi, Tibetan, Dzongkha, Ilocano, Hiligaynon, Waray, Bashkir, Chuvash, Crimean Tatar (Latin), Ossetian, Yakut (Sakha), Romansh, Sardinian, Sicilian, Friulian, Asturian, Aragonese, Upper Sorbian, Northern Sami, Greenlandic, Quechua, Guarani, Aymara, Papiamento, Tok Pisin.

## How they are made

English and Turkish are written together with the program. The other languages are translated by AI programs. Then a script looks at every sentence: values, commands and addresses have to be unchanged, and the script of the language has to be the right one. No script can tell whether a sentence sounds natural, and not every language was read by somebody who speaks it.

So your eyes help most. If a word sounds wrong in your language, [open an issue](https://github.com/boracomet/gocker/issues) or send a pull request. The files are in [`internal/lang`](../internal/lang) and [`internal/lang/new`](../internal/lang/new): the English sentence on the left, yours on the right. If your language is not in any list, ask for it.
