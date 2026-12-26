type IconProps = { size?: number };

function base(size: number) {
  return {
    width: size,
    height: size,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.8,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
  };
}

export const GridIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="3" width="7" height="7" rx="1.5" /><rect x="3" y="14" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /></svg>
);
export const FolderIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z" /></svg>
);
export const CardIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><rect x="2.5" y="5" width="19" height="14" rx="2.5" /><path d="M2.5 10h19M6 15h4" /></svg>
);
export const GearIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><circle cx="12" cy="12" r="3.2" /><path d="M12 2.8v3M12 18.2v3M2.8 12h3M18.2 12h3M5.5 5.5l2.1 2.1M16.4 16.4l2.1 2.1M18.5 5.5l-2.1 2.1M7.6 16.4l-2.1 2.1" /></svg>
);
export const CheckIcon = ({ size = 13 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2.6}><path d="m4.5 12.5 5 5 10-11" /></svg>
);
export const GithubIcon = ({ size = 18 }: IconProps) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .5A11.5 11.5 0 0 0 .5 12a11.5 11.5 0 0 0 7.86 10.92c.58.1.79-.25.79-.55v-2.17c-3.2.7-3.87-1.54-3.87-1.54-.53-1.33-1.28-1.68-1.28-1.68-1.05-.72.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.77 2.7 1.26 3.36.96.1-.75.4-1.26.73-1.55-2.55-.29-5.23-1.28-5.23-5.68 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.05 0 0 .97-.31 3.17 1.18a11 11 0 0 1 5.78 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.59.23 2.76.11 3.05.74.81 1.19 1.83 1.19 3.09 0 4.41-2.69 5.38-5.25 1.28.41.36 1.05 0 2.12 0 1.53-.01 2.76-.01 3.14 0 .3.2.66.8.55A11.5 11.5 0 0 0 23.5 12 11.5 11.5 0 0 0 12 .5Z" /></svg>
);
export const LayersIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="m12 3 9 5-9 5-9-5 9-5Z" /><path d="m3 13 9 5 9-5" /></svg>
);
export const FilterIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M3 5h18l-7 8v5l-4 2v-7L3 5Z" /></svg>
);
export const GlobeIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3c2.5 2.6 3.8 5.7 3.8 9S14.5 18.4 12 21c-2.5-2.6-3.8-5.7-3.8-9S9.5 5.6 12 3Z" /></svg>
);
export const LockIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><rect x="4.5" y="10.5" width="15" height="10" rx="2" /><path d="M8 10.5V7a4 4 0 0 1 8 0v3.5" /></svg>
);
export const BookIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M5 3h13a1 1 0 0 1 1 1v16a1 1 0 0 1-1 1H5Z" /><path d="M5 17.5A2.5 2.5 0 0 1 7.5 15H19" /></svg>
);
export const BanIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><circle cx="12" cy="12" r="9" /><path d="m5.5 5.5 13 13" /></svg>
);
export const RefreshIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M20 12a8 8 0 1 1-2.34-5.66M20 3v4h-4" /></svg>
);
export const ListIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01" strokeWidth={2.4} /></svg>
);
export const HelpIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><circle cx="12" cy="12" r="9" /><path d="M9.5 9.3A2.6 2.6 0 1 1 12 12.5V14M12 17.2h.01" strokeWidth={2.2} /></svg>
);
export const DownloadIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M12 3v12m0 0 4.5-4.5M12 15 7.5 10.5M4 19h16" /></svg>
);
export const BranchIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><circle cx="6" cy="5" r="2.5" /><circle cx="6" cy="19" r="2.5" /><circle cx="18" cy="7" r="2.5" /><path d="M6 7.5v9M18 9.5c0 4-6 3-9.5 5" /></svg>
);
export const ShieldIcon = ({ size = 22 }: IconProps) => (
  <svg {...base(size)}><path d="M12 3 5 5.5v5c0 4.6 3 8.4 7 10 4-1.6 7-5.4 7-10v-5L12 3Z" /><path d="m9 11.5 2.2 2.2L15.5 9" /></svg>
);
export const ArrowIcon = ({ size = 17 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2.2}><path d="M4 12h15m0 0-6-6m6 6-6 6" /></svg>
);
export const ChevronLeftIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2}><path d="m14.5 5.5-6.5 6.5 6.5 6.5" /></svg>
);
export const ChevronRightIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2}><path d="m9.5 5.5 6.5 6.5-6.5 6.5" /></svg>
);
export const ChevronDownIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2}><path d="m5.5 9.5 6.5 6.5 6.5-6.5" /></svg>
);
export const SearchIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)}><circle cx="11" cy="11" r="6.5" /><path d="m20.5 20.5-4.6-4.6" /></svg>
);
export const CloseIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2}><path d="m6 6 12 12M18 6 6 18" /></svg>
);
export const PlusIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)} strokeWidth={2}><path d="M12 5v14M5 12h14" /></svg>
);
export const ExternalIcon = ({ size = 15 }: IconProps) => (
  <svg {...base(size)}><path d="M14 4h6v6M20 4l-9 9" /><path d="M19 13.5V19a1.5 1.5 0 0 1-1.5 1.5h-12A1.5 1.5 0 0 1 4 19V7a1.5 1.5 0 0 1 1.5-1.5H11" /></svg>
);
export const AlertIcon = ({ size = 18 }: IconProps) => (
  <svg {...base(size)}><path d="M12 4 21 20H3Z" /><path d="M12 10v4.4M12 17.2h.01" strokeWidth={2.2} /></svg>
);
export const BoltIcon = ({ size = 18 }: IconProps) => (
  <svg {...base(size)}><path d="M13 2.5 4.5 13.5H11L9.5 21.5 18.5 10H12L13 2.5Z" /></svg>
);
export const StarIcon = ({ size = 18 }: IconProps) => (
  <svg {...base(size)}><path d="m12 3.5 2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.3-4.1 5.9-.9Z" /></svg>
);
export const GiftIcon = ({ size = 18 }: IconProps) => (
  <svg {...base(size)}><rect x="3.5" y="8" width="17" height="4" rx="1" /><path d="M5.5 12v8a1.5 1.5 0 0 0 1.5 1.5h10A1.5 1.5 0 0 0 18.5 20v-8M12 8v13.5M12 8H8.2a2.7 2.7 0 1 1 2.7-2.7c1 0 1.1 2.7 1.1 2.7Zm0 0h3.8a2.7 2.7 0 1 0-2.7-2.7C12.1 5.3 12 8 12 8Z" /></svg>
);
export const CopyIcon = ({ size = 16 }: IconProps) => (
  <svg {...base(size)}><rect x="9" y="9" width="11" height="11" rx="2" /><path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1" /></svg>
);
export const UsersIcon = ({ size = 18 }: IconProps) => (
  <svg {...base(size)}><circle cx="9" cy="8.2" r="3.4" /><path d="M3.4 20c.7-3.2 2.9-4.8 5.6-4.8s4.9 1.6 5.6 4.8M15.6 5.2a3.4 3.4 0 0 1 0 6.1M17.9 15.5c1.5.7 2.4 2.1 2.8 4.5" /></svg>
);
