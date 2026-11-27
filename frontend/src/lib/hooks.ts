import { useQuery } from '@tanstack/react-query';
import { api } from './api';
import type { AgeRange, TestItem } from './types';
import { useAuth } from './store';

export const useTests = (activeOnly = false) =>
  useQuery({
    queryKey: ['tests', activeOnly],
    queryFn: async () => (await api.get<TestItem[]>('/tests', { params: activeOnly ? { active: true } : {} })).data ?? [],
  });

export const useAgeRanges = () =>
  useQuery({ queryKey: ['age-ranges'], queryFn: async () => (await api.get<AgeRange[]>('/age-ranges')).data ?? [] });

export const useIsAdmin = () => useAuth((s) => s.user?.role === 'admin');
