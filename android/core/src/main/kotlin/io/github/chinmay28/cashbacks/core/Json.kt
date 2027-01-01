package io.github.chinmay28.cashbacks.core

/** Malformed JSON, with where it went wrong. */
class JsonException(message: String) : Exception(message)

/**
 * A small JSON reader, so :core needs no library and no Android. It reads a
 * whole document into plain Kotlin values: Map<String, Any?>, List<Any?>,
 * String, Long (integers that fit), Double, Boolean and null.
 */
object Json {
    private const val MAX_DEPTH = 64

    fun parse(text: String): Any? {
        val reader = Reader(text)
        reader.skipSpace()
        val value = reader.value(0)
        reader.skipSpace()
        if (!reader.atEnd()) reader.fail("unexpected text after the document")
        return value
    }

    private class Reader(private val s: String) {
        private var i = 0

        fun atEnd() = i >= s.length

        fun fail(what: String): Nothing = throw JsonException("$what at offset $i")

        fun skipSpace() {
            while (i < s.length && (s[i] == ' ' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t')) i++
        }

        fun value(depth: Int): Any? {
            if (depth > MAX_DEPTH) fail("nested too deeply")
            if (atEnd()) fail("unexpected end")
            return when (val c = s[i]) {
                '{' -> obj(depth)
                '[' -> array(depth)
                '"' -> string()
                't' -> literal("true", true)
                'f' -> literal("false", false)
                'n' -> literal("null", null)
                else -> if (c == '-' || c in '0'..'9') number() else fail("unexpected '$c'")
            }
        }

        private fun literal(word: String, value: Any?): Any? {
            if (!s.startsWith(word, i)) fail("unexpected token")
            i += word.length
            return value
        }

        private fun obj(depth: Int): Map<String, Any?> {
            val out = LinkedHashMap<String, Any?>()
            i++ // {
            skipSpace()
            if (!atEnd() && s[i] == '}') {
                i++
                return out
            }
            while (true) {
                skipSpace()
                if (atEnd() || s[i] != '"') fail("expected a key")
                val key = string()
                skipSpace()
                if (atEnd() || s[i] != ':') fail("expected ':'")
                i++
                skipSpace()
                out[key] = value(depth + 1)
                skipSpace()
                if (atEnd()) fail("unexpected end")
                when (s[i++]) {
                    ',' -> continue
                    '}' -> return out
                    else -> {
                        i--
                        fail("expected ',' or '}'")
                    }
                }
            }
        }

        private fun array(depth: Int): List<Any?> {
            val out = ArrayList<Any?>()
            i++ // [
            skipSpace()
            if (!atEnd() && s[i] == ']') {
                i++
                return out
            }
            while (true) {
                skipSpace()
                out.add(value(depth + 1))
                skipSpace()
                if (atEnd()) fail("unexpected end")
                when (s[i++]) {
                    ',' -> continue
                    ']' -> return out
                    else -> {
                        i--
                        fail("expected ',' or ']'")
                    }
                }
            }
        }

        private fun string(): String {
            i++ // opening quote
            val sb = StringBuilder()
            while (true) {
                if (atEnd()) fail("unterminated string")
                val c = s[i++]
                when {
                    c == '"' -> return sb.toString()
                    c == '\\' -> {
                        if (atEnd()) fail("unterminated escape")
                        when (val e = s[i++]) {
                            '"' -> sb.append('"')
                            '\\' -> sb.append('\\')
                            '/' -> sb.append('/')
                            'b' -> sb.append('\b')
                            'f' -> sb.append('\u000C')
                            'n' -> sb.append('\n')
                            'r' -> sb.append('\r')
                            't' -> sb.append('\t')
                            'u' -> {
                                if (i + 4 > s.length) fail("short \\u escape")
                                val code = s.substring(i, i + 4).toIntOrNull(16)
                                if (code == null || s[i] == '+' || s[i] == '-') fail("bad \\u escape")
                                sb.append(code.toChar())
                                i += 4
                            }
                            else -> {
                                i--
                                fail("bad escape '\\$e'")
                            }
                        }
                    }
                    c < ' ' -> {
                        i--
                        fail("control character in string")
                    }
                    else -> sb.append(c)
                }
            }
        }

        private fun number(): Any {
            val start = i
            if (s[i] == '-') i++
            val intStart = i
            while (i < s.length && s[i] in '0'..'9') i++
            if (i == intStart) fail("expected a digit")
            if (s[intStart] == '0' && i - intStart > 1) {
                i = intStart
                fail("leading zero")
            }
            var integral = true
            if (i < s.length && s[i] == '.') {
                integral = false
                i++
                val fracStart = i
                while (i < s.length && s[i] in '0'..'9') i++
                if (i == fracStart) fail("expected a digit")
            }
            if (i < s.length && (s[i] == 'e' || s[i] == 'E')) {
                integral = false
                i++
                if (i < s.length && (s[i] == '+' || s[i] == '-')) i++
                val expStart = i
                while (i < s.length && s[i] in '0'..'9') i++
                if (i == expStart) fail("expected a digit")
            }
            val text = s.substring(start, i)
            if (integral) text.toLongOrNull()?.let { return it }
            return text.toDouble()
        }
    }
}
