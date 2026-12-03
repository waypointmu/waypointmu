// SPDX-License-Identifier: GPL-3.0-or-later
//go:build wpmu_speech && darwin && cgo

#ifndef WPMU_SPEECH_APPLE_H
#define WPMU_SPEECH_APPLE_H

int wpmuSpeechNew(void);
// wpmuSpeechCheck returns NULL when the process can ask for speech recognition, else a message
// (malloc'd; the caller frees it).
char *wpmuSpeechCheck(void);
void wpmuSpeechStart(int h, int req, const char *lang, const char *vocab);
void wpmuSpeechStop(int h, int req);
void wpmuSpeechCancel(int h);
void wpmuSpeechClose(int h);
char *wpmuSpeechLanguage(const char *lang);
char *wpmuSpeechOSVersion(void);

#endif
