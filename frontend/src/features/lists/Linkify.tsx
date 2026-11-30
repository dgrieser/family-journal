import { Fragment } from 'react';

const URL_RE = /(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]}])/g;

/** Renders text with http(s) URLs as links that open in a new tab. */
export const Linkify = ({ text }: { text: string }) => {
  const parts = text.split(URL_RE);
  return (
    <>
      {parts.map((part, i) =>
        i % 2 === 1 ? (
          <a
            key={i}
            href={part}
            target="_blank"
            rel="noopener noreferrer"
            className="text-violet-700 underline break-all"
            onClick={(e) => e.stopPropagation()}
          >
            {part}
          </a>
        ) : (
          <Fragment key={i}>{part}</Fragment>
        ),
      )}
    </>
  );
};
